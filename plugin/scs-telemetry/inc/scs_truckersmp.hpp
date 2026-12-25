#ifndef SCS_TRUCKERSMP_HPP
#define SCS_TRUCKERSMP_HPP

#include "scs-telemetry-common.hpp"

#define TMP_BLOCK_NAME "TSGPSTruckersMP"
#define TMP_BLOCK_SIZE (48 * 1024)
#define TMP_BLOCK_VERSION 1
#define TMP_BLOCK_MAX_PLAYERS 256

#pragma pack(push, 1)
struct tmpPlayer_t {
  unsigned long long accountId;
  int playerId;
  unsigned char tagColor[4];
  double x, y, z;
  float qw, qx, qy, qz;
  float vx, vy, vz;
  char name[64];
  char tag[48];
};

struct tmpBlock_t {
  // Odd while the plugin writes; a reader retries when it changes during its copy.
  volatile TSGPS_LONG sequence;
  unsigned int version;
  unsigned long long tick;
  unsigned long long serverId;
  unsigned long long accountId;
  unsigned long long companyId;
  unsigned int connected;
  unsigned int faulted;
  unsigned int playerCount;
  unsigned int reserved;
  tmpPlayer_t players[TMP_BLOCK_MAX_PLAYERS];
};
#pragma pack(pop)

static_assert(sizeof(tmpPlayer_t) == 180, "tmpPlayer_t is part of the contract with the pc-server");
static_assert(sizeof(tmpBlock_t) <= TMP_BLOCK_SIZE, "tmpBlock_t exceeds the shared memory");

#endif
