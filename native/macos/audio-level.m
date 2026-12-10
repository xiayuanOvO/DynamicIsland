#import <CoreAudio/CoreAudio.h>
#import <CoreAudio/AudioHardwareTapping.h>
#import <CoreAudio/CATapDescription.h>
#import <Foundation/Foundation.h>
#import <dispatch/dispatch.h>
#import <errno.h>
#import <fcntl.h>
#import <poll.h>
#import <signal.h>
#import <string.h>
#import <unistd.h>

enum { windowSize = 4096 };

// stdin is a lifetime pipe. Its closure must interrupt even a full stdout pipe.
static bool writePacket(const void *data, size_t remaining) {
    const char *bytes = data;
    while (remaining > 0) {
        ssize_t sent = write(STDOUT_FILENO, bytes, remaining);
        if (sent < 0 && errno == EINTR) continue;
        if (sent < 0 && errno == EAGAIN) {
            struct pollfd fds[] = {{STDIN_FILENO, POLLIN, 0}, {STDOUT_FILENO, POLLOUT, 0}};
            int ready = poll(fds, 2, -1);
            if (ready < 0 && errno == EINTR) continue;
            if (ready <= 0 || fds[0].revents || !(fds[1].revents & POLLOUT)) return false;
            continue;
        }
        if (sent <= 0) return false;
        bytes += sent;
        remaining -= (size_t)sent;
    }
    return true;
}

static int capture(void) API_AVAILABLE(macos(14.2));

static int capture(void) {
    CATapDescription *tap = [[CATapDescription alloc] initMonoGlobalTapButExcludeProcesses:@[]];
    tap.privateTap = YES;
    tap.muteBehavior = CATapUnmuted;

    AudioObjectID tapID = kAudioObjectUnknown;
    if (AudioHardwareCreateProcessTap(tap, &tapID) != noErr) return 1;

    AudioObjectPropertyAddress formatAddress = {
        kAudioTapPropertyFormat, kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain
    };
    AudioStreamBasicDescription format = {0};
    UInt32 formatSize = sizeof(format);
    if (AudioObjectGetPropertyData(tapID, &formatAddress, 0, NULL, &formatSize, &format) != noErr ||
        format.mFormatID != kAudioFormatLinearPCM || !(format.mFormatFlags & kAudioFormatFlagIsFloat) ||
        format.mBitsPerChannel != 32 || format.mChannelsPerFrame != 1) {
        AudioHardwareDestroyProcessTap(tapID);
        return 1;
    }

    NSDictionary *configuration = @{
        @kAudioAggregateDeviceNameKey: @"DynamicIsland Audio",
        @kAudioAggregateDeviceUIDKey: NSUUID.UUID.UUIDString,
        @kAudioAggregateDeviceIsPrivateKey: @YES,
        @kAudioAggregateDeviceTapListKey: @[@{
            @kAudioSubTapUIDKey: tap.UUID.UUIDString,
            @kAudioSubTapDriftCompensationKey: @YES
        }]
    };
    AudioObjectID device = kAudioObjectUnknown;
    if (AudioHardwareCreateAggregateDevice((__bridge CFDictionaryRef)configuration, &device) != noErr) {
        AudioHardwareDestroyProcessTap(tapID);
        return 1;
    }

    AudioDeviceIOProcID proc = NULL;
    dispatch_queue_t queue = dispatch_queue_create("DynamicIsland.AudioLevel", DISPATCH_QUEUE_SERIAL);
    __block struct {
        float ring[windowSize];
        UInt32 index;
        int idleTicks;
    } buffer = {0};
    OSStatus status = AudioDeviceCreateIOProcIDWithBlock(&proc, device, queue,
        ^(const AudioTimeStamp *now, const AudioBufferList *input, const AudioTimeStamp *inputTime,
          AudioBufferList *output, const AudioTimeStamp *outputTime) {
        if (!input || input->mNumberBuffers == 0 || !input->mBuffers[0].mData) return;
        const float *samples = input->mBuffers[0].mData;
        const UInt32 count = input->mBuffers[0].mDataByteSize / sizeof(float);
        for (UInt32 i = 0; i < count; ++i) {
            buffer.ring[buffer.index] = samples[i];
            buffer.index = (buffer.index + 1) % windowSize;
        }
        if (count > 0) buffer.idleTicks = 0;
    });
    if (status == noErr) status = AudioDeviceStart(device, proc);
    if (status == noErr) {
        const UInt32 rate = (UInt32)format.mSampleRate;
        float samples[windowSize];
        float *snapshot = samples;
        struct pollfd control = {STDIN_FILENO, POLLIN, 0};
        if (!writePacket(&rate, sizeof(rate))) status = kAudioHardwareUnspecifiedError;
        while (status == noErr) {
            // Only the snapshot touches the real-time queue. Pipe I/O stays here.
            dispatch_sync(queue, ^{
                if (buffer.idleTicks < 4 && ++buffer.idleTicks == 4) {
                    memset(buffer.ring, 0, sizeof(buffer.ring));
                }
                memcpy(snapshot, buffer.ring + buffer.index, (windowSize - buffer.index) * sizeof(float));
                memcpy(snapshot + windowSize - buffer.index, buffer.ring, buffer.index * sizeof(float));
            });
            if (!writePacket(samples, sizeof(samples))) {
                status = kAudioHardwareUnspecifiedError;
                break;
            }
            int ready;
            do {
                ready = poll(&control, 1, 32);
            } while (ready < 0 && errno == EINTR);
            if (ready != 0) break;
        }
        AudioDeviceStop(device, proc);
    }
    if (proc) AudioDeviceDestroyIOProcID(device, proc);
    AudioHardwareDestroyAggregateDevice(device);
    AudioHardwareDestroyProcessTap(tapID);
    return status == noErr ? 0 : 1;
}

int main(void) {
    signal(SIGPIPE, SIG_IGN);
    int flags = fcntl(STDOUT_FILENO, F_GETFL);
    if (flags < 0 || fcntl(STDOUT_FILENO, F_SETFL, flags | O_NONBLOCK) < 0) return 1;
    @autoreleasepool {
        if (@available(macOS 14.2, *)) return capture();
        return 1;
    }
}
