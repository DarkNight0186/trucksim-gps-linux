#include "scs_gps_sync.hpp"

#include <windows.h>

#include <cstring>

#include "scssdk_input.h"
#include "scs-telemetry-common.hpp"
#include "scs_infotainment.hpp"

extern scsTelemetryMap_t* telem_ptr;

static_assert(sizeof(scsTelemetryMap_t) <= SCS_GPS_SYNC_OFFSET, "map overlaps the GPS sync zone");
static_assert(SCS_GPS_SYNC_OFFSET + sizeof(scsGpsSync_t) <= SCS_PLUGIN_MMF_SIZE, "GPS sync zone exceeds the shared memory");

namespace {

// A semantical device feeds every input it declares on each frame.
const scs_input_device_input_t inputs[] = {
    {"quicksave", "Quick save", SCS_VALUE_TYPE_bool},
    {"infotainment", "Infotainment", SCS_VALUE_TYPE_bool},
};
const unsigned int input_count = sizeof(inputs) / sizeof(inputs[0]);
const unsigned int infotainment_input = 1;

const ULONGLONG press_timeout_ms = 10000;
const ULONGLONG press_interval_ms = 5000;

bool input_active = false;
unsigned int served = 0;
unsigned int serving = 0;
ULONGLONG press_started = 0;
ULONGLONG press_delivered = 0;
ULONGLONG last_press = 0;
bool last_sent[input_count] = {};
bool resync[input_count] = {};
bool emitted_this_frame = false;

volatile scsGpsSync_t* zone() {
  if (telem_ptr == nullptr) return nullptr;
  return reinterpret_cast<volatile scsGpsSync_t*>(reinterpret_cast<char*>(telem_ptr) + SCS_GPS_SYNC_OFFSET);
}

void finish_press(bool delivered) {
  served = serving;
  press_started = 0;
  press_delivered = 0;
  auto* sync = zone();
  if (sync == nullptr) return;
  if (delivered) sync->pressCount = sync->pressCount + 1;
  sync->pressAck = served;
}

SCSAPI_VOID input_active_changed(const scs_u8_t active, const scs_context_t) {
  input_active = active != 0;
  auto* sync = zone();
  if (sync != nullptr) sync->inputActive = input_active ? 1 : 0;
}

bool wanted(unsigned int index, ULONGLONG now) {
  if (index == infotainment_input) return infotainment_press_wanted(now);
  return press_started != 0 && (press_delivered == 0 || now - press_delivered < press_hold_ms);
}

void sent(unsigned int index, bool want, ULONGLONG now) {
  if (index == infotainment_input) {
    infotainment_press_sent(want, now);
  } else if (want && press_delivered == 0) {
    press_delivered = now;
  } else if (!want && press_started != 0) {
    finish_press(true);
  }
}

// Called repeatedly each frame until it returns not_found: at most one event per frame,
// and only when a wanted value changes.
SCSAPI_RESULT input_event(scs_input_event_t* const event_info, const scs_u32_t flags, const scs_context_t) {
  if (flags & SCS_INPUT_EVENT_CALLBACK_FLAG_first_in_frame) emitted_this_frame = false;
  if (flags & SCS_INPUT_EVENT_CALLBACK_FLAG_first_after_activation) {
    for (unsigned int i = 0; i < input_count; ++i) resync[i] = true;
  }
  if (emitted_this_frame) return SCS_RESULT_not_found;

  ULONGLONG now = GetTickCount64();
  for (unsigned int i = 0; i < input_count; ++i) {
    bool want = wanted(i, now);
    if (want == last_sent[i] && !resync[i]) continue;
    event_info->input_index = i;
    event_info->value_bool.value = want ? 1 : 0;
    last_sent[i] = want;
    resync[i] = false;
    emitted_this_frame = true;
    sent(i, want, now);
    return SCS_RESULT_ok;
  }
  return SCS_RESULT_not_found;
}

}  // namespace

void gps_sync_attach() {
  served = 0;
  press_started = 0;
  press_delivered = 0;
  zone()->inputActive = input_active ? 1 : 0;
}

void gps_sync_frame_start() {
  auto* sync = zone();
  if (sync == nullptr) return;
  ULONGLONG now = GetTickCount64();
  if (press_started != 0) {
    if (now - press_started >= press_timeout_ms) finish_press(press_delivered != 0);
    return;
  }
  unsigned int request = sync->pressRequest;
  if (request == served || now - last_press < press_interval_ms) return;
  serving = request;
  press_started = now;
  last_press = now;
}

SCSAPI_RESULT scs_input_init(const scs_u32_t version, const scs_input_init_params_t* const params) {
  if (version != SCS_INPUT_VERSION_1_00) return SCS_RESULT_unsupported;
  const auto* version_params = static_cast<const scs_input_init_params_v100_t*>(params);

  scs_input_device_t device;
  memset(&device, 0, sizeof(device));
  device.name = "tsgps_sync";
  device.display_name = "TruckSim GPS";
  device.type = SCS_INPUT_DEVICE_TYPE_semantical;
  device.input_count = sizeof(inputs) / sizeof(inputs[0]);
  device.inputs = inputs;
  device.input_active_callback = input_active_changed;
  device.input_event_callback = input_event;
  return version_params->register_device(&device);
}

SCSAPI_VOID scs_input_shutdown(void) {
  input_active_changed(0, nullptr);
}
