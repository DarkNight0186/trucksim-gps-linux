#include <TruckersMP/TruckersMP.hxx>

#include <windows.h>

#include <cstring>
#include <string>

#include "scs_truckersmp.hpp"
#include "sharedmemory.hpp"

using namespace TruckersMP;

namespace {

const ULONGLONG write_interval_ms = 250;
const ULONGLONG first_write_delay_ms = 10000;
// Reading players right after init crashed the TruckersMP client: wait for the connection to settle.
const ULONGLONG players_after_connect_ms = 5000;

// Freed only in truckersmp_shutdown: a static destructor could run after TruckersMP unloaded.
Session* session = nullptr;
SharedMemory* memory = nullptr;
tmpBlock_t* block = nullptr;
ULONGLONG next_write = 0;
ULONGLONG connected_at = 0;
bool faulted = false;

void copy_utf8(char* target, size_t size, const std::string& value) {
  size_t length = value.size() < size - 1 ? value.size() : size - 1;
  while (length > 0 && length < value.size() && (static_cast<unsigned char>(value[length]) & 0xC0) == 0x80) length--;
  memcpy(target, value.data(), length);
  target[length] = 0;
}

// Wine's tick count has no fixed relation to a Linux clock, so the block carries UTC milliseconds.
unsigned long long utc_ms() {
  FILETIME now;
  GetSystemTimeAsFileTime(&now);
  ULARGE_INTEGER ticks;
  ticks.LowPart = now.dwLowDateTime;
  ticks.HighPart = now.dwHighDateTime;
  return (ticks.QuadPart - 116444736000000000ULL) / 10000;
}

void begin_write() {
  InterlockedIncrement(&block->sequence);
}

void end_write() {
  block->tick = utc_ms();
  InterlockedIncrement(&block->sequence);
}

unsigned int write_players() {
  std::optional<std::vector<Player>> players = session->Player().GetAllPlayers();
  if (!players) return 0;
  unsigned int count = 0;
  for (const Player& player : *players) {
    if (count == TMP_BLOCK_MAX_PLAYERS) break;
    std::optional<Vehicle> vehicle = player.GetVehicle();
    if (!vehicle) continue;
    std::optional<Placement> placement = vehicle->GetPlacement();
    if (!placement) continue;

    tmpPlayer_t& target = block->players[count];
    target.accountId = player.GetAccountID().value_or(0);
    target.playerId = player.GetPlayerID().value_or(-1);
    Color color = player.GetTagColor().value_or(Color{});
    target.tagColor[0] = color.r;
    target.tagColor[1] = color.g;
    target.tagColor[2] = color.b;
    target.tagColor[3] = color.a;
    target.x = placement->position.x;
    target.y = placement->position.y;
    target.z = placement->position.z;
    target.qw = placement->rotation.w;
    target.qx = placement->rotation.x;
    target.qy = placement->rotation.y;
    target.qz = placement->rotation.z;
    Float3 velocity = vehicle->GetLinearVelocity().value_or(Float3{});
    target.vx = velocity.x;
    target.vy = velocity.y;
    target.vz = velocity.z;
    copy_utf8(target.name, sizeof(target.name), player.GetUsername().value_or(""));
    copy_utf8(target.tag, sizeof(target.tag), player.GetTagText().value_or(""));
    count++;
  }
  return count;
}

void write_snapshot() {
  begin_write();
  bool connected = session->Network().IsConnected().value_or(false);
  block->connected = connected ? 1 : 0;
  block->serverId = session->Network().GetGameServerID().value_or(0);
  block->accountId = session->Account().GetAccountID().value_or(0);
  block->companyId = session->Account().GetCompanyID().value_or(0);
  if (connected && connected_at == 0) connected_at = GetTickCount64();
  bool settled = connected && GetTickCount64() - connected_at >= players_after_connect_ms;
  block->playerCount = settled ? write_players() : 0;
  end_write();
}

bool write_snapshot_guarded() {
  __try {
    write_snapshot();
    return true;
  } __except (EXCEPTION_EXECUTE_HANDLER) {
    return false;
  }
}

void on_frame() {
  if (faulted) return;
  ULONGLONG now = GetTickCount64();
  if (now < next_write) return;
  next_write = now + write_interval_ms;
  if (write_snapshot_guarded()) return;

  faulted = true;
  block->connected = 0;
  block->playerCount = 0;
  block->faulted = 1;
  block->tick = utc_ms();
  block->sequence = (block->sequence | 1) + 1;
}

void release() {
  delete session;
  session = nullptr;
  block = nullptr;
  if (memory != nullptr) {
    memory->Close();
    delete memory;
    memory = nullptr;
  }
}

}  // namespace

TMP_EXPORT bool TMP_API truckersmp_init(const TruckersMP_Host* host, TruckersMP_PluginDesc* desc) {
  PluginInfo info;
  info.m_name = "TruckSim GPS";
  info.m_author = "TruckSim GPS";
  info.m_version = "1.0.0";
  info.m_description = "Writes TruckersMP player data to shared memory.";
  FillPluginDesc(desc, info);

  try {
    session = Session::Create(host).release();
    if (session == nullptr || !session->Player().IsAvailable() || !session->Vehicle().IsAvailable() ||
        !session->Network().IsAvailable() || !session->Account().IsAvailable() || !session->Render().IsAvailable()) {
      release();
      return false;
    }

    memory = new SharedMemory(TMP_BLOCK_NAME, TMP_BLOCK_SIZE);
    if (!memory->Hooked()) {
      release();
      return false;
    }
    block = static_cast<tmpBlock_t*>(memory->GetBuffer());
    block->version = TMP_BLOCK_VERSION;
    faulted = false;
    connected_at = 0;
    next_write = GetTickCount64() + first_write_delay_ms;

    session->Network().OnConnected.Register([] { connected_at = GetTickCount64(); });
    session->Network().OnDisconnected.Register([] { connected_at = 0; });
    session->Render().OnPreRender.Register([] { on_frame(); });
  } catch (...) {
    release();
    return false;
  }
  return true;
}

TMP_EXPORT void TMP_API truckersmp_shutdown(void) {
  if (block != nullptr) {
    begin_write();
    block->connected = 0;
    block->playerCount = 0;
    end_write();
  }
  release();
}
