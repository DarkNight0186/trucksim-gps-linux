#include "sharedmemory.hpp"

#include <string>

#ifdef _WIN32

SharedMemory::SharedMemory(const char* name, unsigned int size) : mapsize(size) {
    const std::string path = std::string("Z:\\dev\\shm\\") + name;
    hFile = CreateFileA(path.c_str(), GENERIC_READ | GENERIC_WRITE, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
                        nullptr, OPEN_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (hFile == INVALID_HANDLE_VALUE) return;
    hMapFile = CreateFileMappingA(hFile, nullptr, PAGE_READWRITE, 0, size, nullptr);
    if (hMapFile != nullptr) pBufferPtr = MapViewOfFile(hMapFile, FILE_MAP_ALL_ACCESS, 0, 0, size);
    if (pBufferPtr == nullptr) {
        Close();
        return;
    }
    memset(pBufferPtr, 0, size);
}

void SharedMemory::Close() {
    if (pBufferPtr != nullptr) UnmapViewOfFile(pBufferPtr);
    if (hMapFile != nullptr) CloseHandle(hMapFile);
    if (hFile != INVALID_HANDLE_VALUE) CloseHandle(hFile);
    pBufferPtr = nullptr;
    hMapFile = nullptr;
    hFile = INVALID_HANDLE_VALUE;
}

#else

#include <fcntl.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>

// open() on /dev/shm instead of shm_open(): the same file, without needing librt or a recent glibc in
// Steam's runtime container.
SharedMemory::SharedMemory(const char* name, unsigned int size) : mapsize(size) {
    const std::string path = std::string("/dev/shm/") + name;
    const int fd = open(path.c_str(), O_CREAT | O_RDWR | O_NOFOLLOW | O_CLOEXEC, 0600);
    if (fd < 0) return;
    struct stat info;
    if (fstat(fd, &info) == 0 && info.st_uid == geteuid() && S_ISREG(info.st_mode) &&
        (info.st_size >= static_cast<off_t>(size) || ftruncate(fd, size) == 0)) {
        void* view = mmap(nullptr, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
        if (view != MAP_FAILED) pBufferPtr = view;
    }
    close(fd);
    if (pBufferPtr != nullptr) memset(pBufferPtr, 0, size);
}

// The file stays: the server keeps it mapped across game sessions.
void SharedMemory::Close() {
    if (pBufferPtr != nullptr) munmap(pBufferPtr, mapsize);
    pBufferPtr = nullptr;
}

#endif
