#ifndef SHAREDMEMORY_HPP
#define SHAREDMEMORY_HPP
#include <windows.h>
#include <stdio.h>
#include <stdlib.h>
#include "scs-telemetry-common.hpp"

// Every block is a file in /dev/shm. The native plugin maps it directly; the Proton build maps the same
// file through Wine's Z: drive. Either way the Linux server reads the same bytes.
class SharedMemory
{
        void* pBufferPtr = nullptr;
        unsigned int mapsize;
#ifdef _WIN32
        HANDLE hFile = INVALID_HANDLE_VALUE;
        HANDLE hMapFile = nullptr;
#endif
public:
        bool Hooked() { return pBufferPtr != nullptr; }
        void* GetBuffer() { return pBufferPtr; }

        SharedMemory(const char* name, unsigned int size);
        void Close();
};

#endif
