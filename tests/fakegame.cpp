// Stands in for the game: loads the plugin and drives it through the SCS SDK like ETS2 does.
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <map>
#include <string>
#include <vector>
#include "scssdk_telemetry.h"
#include "scssdk_input.h"
#include "eurotrucks2/scssdk_eut2.h"
#include "eurotrucks2/scssdk_telemetry_eut2.h"
#ifdef _WIN32
#include <windows.h>
#define LOAD(p) (void*)LoadLibraryA(p)
#define SYM(h,n) (void*)GetProcAddress((HMODULE)h,n)
#define NAP(ms) Sleep(ms)
#define PLUGIN "plugins\\trucksim-gps-telemetry.dll"
#else
#include <dlfcn.h>
#include <unistd.h>
#define LOAD(p) dlopen(p, RTLD_NOW|RTLD_LOCAL)
#define SYM(h,n) dlsym(h,n)
#define NAP(ms) usleep((ms)*1000)
#define PLUGIN "./plugins/trucksim-gps-telemetry.so"
#endif
struct Ch { scs_telemetry_channel_callback_t cb; scs_context_t ctx; };
std::map<std::string, Ch> channels;
std::map<unsigned, std::pair<scs_telemetry_event_callback_t, scs_context_t>> events;
scs_input_device_t device; 
SCSAPI_VOID logger(const scs_log_type_t, const scs_string_t m) { printf("[log] %s\n", m); }
SCSAPI_RESULT reg_ev(const scs_event_t e, const scs_telemetry_event_callback_t cb, const scs_context_t c) { events[e] = {cb, c}; return SCS_RESULT_ok; }
SCSAPI_RESULT unreg_ev(const scs_event_t) { return SCS_RESULT_ok; }
SCSAPI_RESULT reg_ch(const scs_string_t n, const scs_u32_t i, const scs_value_type_t, const scs_u32_t, const scs_telemetry_channel_callback_t cb, const scs_context_t c) {
  channels[std::string(n) + "#" + std::to_string(i)] = {cb, c}; return SCS_RESULT_ok; }
SCSAPI_RESULT unreg_ch(const scs_string_t, const scs_u32_t, const scs_value_type_t) { return SCS_RESULT_ok; }
SCSAPI_RESULT reg_dev(const scs_input_device_t* d) { device = *d; return SCS_RESULT_ok; }
void set(const char* n, scs_value_t v) { auto it = channels.find(std::string(n) + "#4294967295"); if (it == channels.end()) { printf("no channel %s\n", n); return; } it->second.cb(n, SCS_U32_NIL, &v, it->second.ctx); }
scs_value_t fl(float f) { scs_value_t v{}; v.type = SCS_VALUE_TYPE_float; v.value_float.value = f; return v; }
scs_value_t u(unsigned f) { scs_value_t v{}; v.type = SCS_VALUE_TYPE_u32; v.value_u32.value = f; return v; }
scs_value_t si(int f) { scs_value_t v{}; v.type = SCS_VALUE_TYPE_s32; v.value_s32.value = f; return v; }
scs_value_t bo(bool f) { scs_value_t v{}; v.type = SCS_VALUE_TYPE_bool; v.value_bool.value = f; return v; }
scs_value_t str(const char* f) { scs_value_t v{}; v.type = SCS_VALUE_TYPE_string; v.value_string.value = f; return v; }
scs_value_t u64(unsigned long long f) { scs_value_t v{}; v.type = SCS_VALUE_TYPE_u64; v.value_u64.value = f; return v; }
scs_value_t s64(long long f) { scs_value_t v{}; v.type = SCS_VALUE_TYPE_s64; v.value_s64.value = f; return v; }
void config(const char* id, std::vector<scs_named_value_t> a) { a.push_back(scs_named_value_t{}); scs_telemetry_configuration_t c{id, a.data()}; auto& e = events[SCS_TELEMETRY_EVENT_configuration]; e.first(SCS_TELEMETRY_EVENT_configuration, &c, e.second); }
void gameplay(const char* id, std::vector<scs_named_value_t> a) { a.push_back(scs_named_value_t{}); scs_telemetry_gameplay_event_t c{id, a.data()}; auto& e = events[SCS_TELEMETRY_EVENT_gameplay]; e.first(SCS_TELEMETRY_EVENT_gameplay, &c, e.second); }
scs_named_value_t nv(const char* n, scs_value_t v) { scs_named_value_t r{}; r.name = n; r.index = SCS_U32_NIL; r.value = v; return r; }
int main(int argc, char** argv) {
  setvbuf(stdout, nullptr, _IONBF, 0);
  int seconds = argc > 1 ? atoi(argv[1]) : 10;
  void* h = LOAD(PLUGIN);
  if (!h) {
#ifndef _WIN32
    puts(dlerror());
#else
    printf("load failed %lu\n", GetLastError());
#endif
    return 1; }
  auto init = (SCSAPI_RESULT (*)(scs_u32_t, const scs_telemetry_init_params_t*))SYM(h, "scs_telemetry_init");
  auto down = (SCSAPI_VOID (*)())SYM(h, "scs_telemetry_shutdown");
  auto iinit = (SCSAPI_RESULT (*)(scs_u32_t, const scs_input_init_params_t*))SYM(h, "scs_input_init");
  scs_telemetry_init_params_v101_t p{};
  p.common.game_name = "Euro Truck Simulator 2"; p.common.game_id = SCS_GAME_ID_EUT2; p.common.game_version = SCS_MAKE_VERSION(1, 19); p.common.log = logger;
  p.register_for_event = reg_ev; p.unregister_from_event = unreg_ev; p.register_for_channel = reg_ch; p.unregister_from_channel = unreg_ch;
  scs_input_init_params_v100_t ip{}; ip.common = p.common; ip.register_device = reg_dev;
  printf("init %d input %d channels %zu\n", init(SCS_TELEMETRY_VERSION_1_01, &p), iinit(SCS_INPUT_VERSION_1_00, &ip), channels.size());
  if (device.input_active_callback) device.input_active_callback(1, device.callback_context);
  config("truck", {nv("brand_id", str("scania")), nv("brand", str("Scania")), nv("id", str("vehicle.scania.s_2016")), nv("name", str("S")), nv("fuel.capacity", fl(1000)), nv("license.plate", str("B TS 42")), nv("license.plate.country", str("Germany")), nv("rpm.limit", fl(2400))});
  config("job", {nv("cargo.id", str("cheese")), nv("cargo", str("K\xC3\xA4se")), nv("cargo.mass", fl(20500)), nv("destination.city.id", str("koln")), nv("destination.city", str("K\xC3\xB6ln")), nv("destination.company.id", str("eurogoodies")), nv("destination.company", str("EuroGoodies")), nv("source.city.id", str("berlin")), nv("source.city", str("Berlin")), nv("source.company.id", str("tradeaux")), nv("source.company", str("Tradeaux")), nv("income", u64(25000)), nv("delivery.time", u(3000)), nv("planned_distance.km", u(570)), nv("cargo.loaded", bo(true)), nv("job.market", str("freight_market"))});
  { auto& e = events[SCS_TELEMETRY_EVENT_started]; e.first(SCS_TELEMETRY_EVENT_started, nullptr, e.second); }
  bool saved = false; int presses = 0;
  for (int f = 0; f < seconds * 50; ++f) {
    scs_telemetry_frame_start_t fs{}; fs.render_time = fs.simulation_time = fs.paused_simulation_time = f * 20000ull;
    auto& e = events[SCS_TELEMETRY_EVENT_frame_start]; e.first(SCS_TELEMETRY_EVENT_frame_start, &fs, e.second);
    set(SCS_TELEMETRY_CHANNEL_game_time, u(1500)); set(SCS_TELEMETRY_CHANNEL_local_scale, fl(19));
    set(SCS_TELEMETRY_CHANNEL_next_rest_stop, si(400));
    set(SCS_TELEMETRY_TRUCK_CHANNEL_speed, fl(22.5f)); set(SCS_TELEMETRY_TRUCK_CHANNEL_fuel, fl(640.5f));
    set(SCS_TELEMETRY_TRUCK_CHANNEL_engine_gear, si(-1));
    set(SCS_TELEMETRY_TRUCK_CHANNEL_navigation_speed_limit, fl(25)); set(SCS_TELEMETRY_TRUCK_CHANNEL_navigation_distance, fl(123456)); set(SCS_TELEMETRY_TRUCK_CHANNEL_navigation_time, fl(7200.5f));
    scs_value_t pl{}; pl.type = SCS_VALUE_TYPE_dplacement; pl.value_dplacement.position = {10123.25, 45.5, -9876.75}; pl.value_dplacement.orientation = {0.25f, 0, 0};
    set(SCS_TELEMETRY_TRUCK_CHANNEL_world_placement, pl); set("trailer.0.world.placement", pl); set("trailer.0.connected", bo(true));
    if (f == 20) gameplay("player.tollgate.paid", {nv("pay.amount", s64(42))});
    scs_input_event_t ev{}; int flag = SCS_INPUT_EVENT_CALLBACK_FLAG_first_in_frame | (f == 0 ? SCS_INPUT_EVENT_CALLBACK_FLAG_first_after_activation : 0);
    while (device.input_event_callback && device.input_event_callback(&ev, flag, device.callback_context) == SCS_RESULT_ok) { flag = 0; if (ev.input_index == 0 && ev.value_bool.value) printf("QUICKSAVE pressed %d\n", ++presses); }
    NAP(20);
  }
  down(); puts("bye"); return 0;
}
