#include "scs_infotainment.hpp"

#include <windows.h>

#include <cstddef>

#include "scs-telemetry-common.hpp"
#include "scs_gps_sync.hpp"
#include "scs_memory_search.hpp"

extern scsTelemetryMap_t* telem_ptr;

static_assert(SCS_GPS_SYNC_OFFSET + sizeof(scsGpsSync_t) <= SCS_INFOTAINMENT_OFFSET, "infotainment zone overlaps the GPS sync zone");
static_assert(SCS_INFOTAINMENT_OFFSET + sizeof(scsInfotainment_t) <= SCS_PLUGIN_MMF_SIZE, "infotainment zone exceeds the shared memory");
static_assert(offsetof(scsInfotainment_t, recipe) == 64, "infotainment zone header changed");
static_assert(SCS_INFOTAINMENT_RECIPE_SIZE == RECIPE_MAX_TEXT, "recipe size differs");

namespace {

const ULONGLONG read_interval_ms = 100;
const ULONGLONG press_wait_ms = 1000;
const ULONGLONG inconsistent_limit_ms = 1000;
const ULONGLONG recipe_wait_ms = 30000;
const unsigned int page_not_ready = 0xFFFFFFFF;

char recipe_text[SCS_INFOTAINMENT_RECIPE_SIZE];
recipe_t recipe;
recipe_located_t located;
unsigned int recipe_serial = 0;
ULONGLONG recipe_taken = 0;
unsigned int status = INFOTAINMENT_NO_RECIPE;
unsigned int page = 0;
unsigned int pages = 0;
ULONGLONG inconsistent_since = 0;
ULONGLONG last_read = 0;

unsigned int handled_request = 0;
unsigned int active_request = 0;
unsigned int target = 0;
unsigned int presses = 0;
unsigned int page_before = 0;
ULONGLONG press_started = 0;
ULONGLONG press_delivered = 0;
bool press_released = false;
bool held = false;
ULONGLONG held_wait_started = 0;

volatile scsInfotainment_t* zone() {
  if (telem_ptr == nullptr) return nullptr;
  return reinterpret_cast<volatile scsInfotainment_t*>(reinterpret_cast<char*>(telem_ptr) + SCS_INFOTAINMENT_OFFSET);
}

bool reading() { return status == INFOTAINMENT_OK || status == INFOTAINMENT_NOT_READY; }

void publish(volatile scsInfotainment_t* z) {
  z->page = page;
  z->pages = pages;
  z->status = status;
  z->statusSerial = recipe_serial;
}

void read_state(ULONGLONG now) {
  uint32_t value = 0, count = 0;
  memory_read_t result = recipe_read(located, &value, &count);
  if (result == MEMORY_READ_FAULT) {
    status = INFOTAINMENT_UNAVAILABLE;
    page = 0;
    pages = 0;
    return;
  }
  page = result == MEMORY_READ_OK ? value : page_not_ready;
  pages = result == MEMORY_READ_OK ? count : 0;
  bool consistent = page == page_not_ready || (pages <= located.children[CHILDREN_MAX] && (pages == 0 || page < pages));
  if (consistent) {
    inconsistent_since = 0;
  } else if (inconsistent_since == 0) {
    inconsistent_since = now;
  }
  if (!consistent && now - inconsistent_since >= inconsistent_limit_ms) {
    status = INFOTAINMENT_UNAVAILABLE;
  } else if (consistent && page != page_not_ready) {
    status = INFOTAINMENT_OK;
  } else {
    status = INFOTAINMENT_NOT_READY;
    page = page_not_ready;
  }
}

void take_recipe(volatile scsInfotainment_t* z, ULONGLONG now) {
  unsigned int serial = z->recipeSerial;
  if (serial == recipe_serial || reading() || (recipe_taken != 0 && now - recipe_taken < recipe_wait_ms)) return;
  unsigned int length = z->recipeLength;
  bool fits = length <= SCS_INFOTAINMENT_RECIPE_SIZE;
  for (unsigned int i = 0; fits && i < length; ++i) recipe_text[i] = z->recipe[i];
  if (z->recipeSerial != serial) return;
  recipe_serial = serial;
  recipe_taken = now;
  inconsistent_since = 0;
  press_started = 0;
  page = 0;
  pages = 0;
  if (serial == 0 || length == 0) {
    status = INFOTAINMENT_NO_RECIPE;
  } else if (!fits || !recipe_parse(recipe_text, length, &recipe)) {
    status = INFOTAINMENT_BAD_RECIPE;
  } else {
    status = INFOTAINMENT_SEARCHING;
    publish(z);
    status = recipe_locate_module(GetModuleHandle(nullptr), recipe, &located) ? INFOTAINMENT_NOT_READY
                                                                              : INFOTAINMENT_UNAVAILABLE;
    last_read = 0;
  }
  publish(z);
}

void finish(volatile scsInfotainment_t* z, unsigned int result) {
  press_started = 0;
  z->requestResult = result;
  z->requestAck = active_request;
  active_request = 0;
}

void step_request(volatile scsInfotainment_t* z, ULONGLONG now) {
  if (!reading()) press_started = 0;
  if (press_started != 0) {
    bool changed = status == INFOTAINMENT_OK && page != page_before;
    bool waited = press_delivered == 0 ? now - press_started >= press_wait_ms : now - press_delivered >= press_wait_ms;
    if (!(press_released && changed) && !waited) return;
    press_started = 0;
    if (!changed) {
      finish(z, INFOTAINMENT_IGNORED);
      return;
    }
  }
  if (status != INFOTAINMENT_OK || target >= pages) {
    finish(z, INFOTAINMENT_REJECTED);
  } else if (page == target) {
    finish(z, INFOTAINMENT_DONE);
  } else if (presses >= pages) {
    finish(z, INFOTAINMENT_GAVE_UP);
  } else if (held) {
    if (held_wait_started == 0) held_wait_started = now;
    if (now - held_wait_started >= press_wait_ms) finish(z, INFOTAINMENT_IGNORED);
  } else {
    held_wait_started = 0;
    ++presses;
    page_before = page;
    press_started = now;
    press_delivered = 0;
    press_released = false;
  }
}

}  // namespace

void infotainment_attach() {
  recipe_serial = 0;
  recipe_taken = 0;
  status = INFOTAINMENT_NO_RECIPE;
  page = 0;
  pages = 0;
  handled_request = 0;
  active_request = 0;
  press_started = 0;
  held = false;
  publish(zone());
}

void infotainment_frame_start() {
  auto* z = zone();
  if (z == nullptr) return;
  ULONGLONG now = GetTickCount64();
  take_recipe(z, now);
  unsigned int request = z->request;
  if (request != handled_request) {
    handled_request = request;
    active_request = request;
    target = z->target;
    presses = 0;
    press_started = 0;
    held_wait_started = 0;
  }
  bool busy = active_request != 0 || press_started != 0;
  if (reading() && (busy || now - last_read >= read_interval_ms)) {
    read_state(now);
    last_read = now;
    publish(z);
  }
  if (active_request != 0) step_request(z, now);
}

void infotainment_truck_config() {
  auto* z = zone();
  if (z != nullptr) z->truckConfigCount = z->truckConfigCount + 1;
}

bool infotainment_press_wanted(unsigned long long now) {
  return press_started != 0 && (press_delivered == 0 || now - press_delivered < press_hold_ms);
}

void infotainment_press_sent(bool down, unsigned long long now) {
  held = down;
  if (press_started == 0) return;
  if (down && press_delivered == 0) {
    press_delivered = now;
    auto* z = zone();
    if (z != nullptr) z->pressCount = z->pressCount + 1;
  } else if (!down && press_delivered != 0) {
    press_released = true;
  }
}
