#!/bin/sh
# Builds the native plugin (.so) and, when clang and mingw-w64 are installed, the Proton plugin (.dll).
set -e
cd "$(dirname "$0")"
OUT="${1:-../dist/plugins}"
mkdir -p "$OUT"
INC="-Iscs-telemetry/inc -Iscs_sdk/include"
SRC=$(ls scs-telemetry/src/*.cpp)
# zig pins an old glibc, so one .so loads on every distribution and in Steam's runtime containers.
# Without it the system compiler is used, which is fine for a plugin that stays on this machine.
if [ -z "$CXX" ]; then
  if python3 -c 'import ziglang' 2>/dev/null; then
    CXX="python3 -m ziglang c++ -target x86_64-linux-gnu.2.17"
  else
    CXX="g++ -static-libstdc++ -static-libgcc"
  fi
fi
$CXX -std=c++17 -O2 -fPIC -shared -w -Iscs-telemetry/compat $INC \
  $(echo "$SRC" | grep -v truckersmp) \
  -Wl,--version-script=scs-telemetry/linux.map -Wl,-z,defs -s -o "$OUT/trucksim-gps-telemetry.so"
echo "built $OUT/trucksim-gps-telemetry.so"
if command -v clang++ >/dev/null && [ -d /usr/x86_64-w64-mingw32 ]; then
  clang++ --target=x86_64-w64-mingw32 -std=c++17 -O2 -shared -w -fms-extensions -D_CRT_SECURE_NO_WARNINGS \
    $INC -Iscs-telemetry/truckersmp_sdk/include $SRC scs-telemetry/proton.def \
    -static -s -o "$OUT/trucksim-gps-telemetry.dll"
  echo "built $OUT/trucksim-gps-telemetry.dll"
else
  echo "skipped the Proton plugin (needs clang and mingw-w64)"
fi
