#define WIN32_LEAN_AND_MEAN
#define NOMINMAX
#define _WIN32_WINNT 0x0A00
#include <windows.h>
#include <audioclient.h>
#include <d3d11.h>
#include <dxgi1_2.h>
#include <fcntl.h>
#include <io.h>
#include <mfapi.h>
#include <mfidl.h>
#include <mfreadwrite.h>
#include <mmdeviceapi.h>
#include <wincodec.h>
#include <wrl/client.h>
#include <initguid.h>
#include <propkeydef.h>
#include <functiondiscoverykeys_devpkey.h>

#include <algorithm>
#include <atomic>
#include <cerrno>
#include <climits>
#include <cstddef>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <cwchar>
#include <deque>
#include <memory>
#include <optional>
#include <string>
#include <string_view>
#include <thread>
#include <vector>

namespace {

using Microsoft::WRL::ComPtr;

#define RETURN_FAILED(expression) do { \
    const HRESULT result = (expression); \
    if (FAILED(result)) return result; \
} while (false)

constexpr LONGLONG ticksPerSecond = 10'000'000;
constexpr UINT32 frameRate = 30;
constexpr UINT32 sampleRate = 48'000;
constexpr UINT32 channels = 2;
constexpr UINT32 audioBlock = channels * sizeof(int16_t);

LONGLONG clockNow() {
    static const LONGLONG frequency = [] {
        LARGE_INTEGER value;
        QueryPerformanceFrequency(&value);
        return value.QuadPart;
    }();
    LARGE_INTEGER now;
    QueryPerformanceCounter(&now);
    return (now.QuadPart / frequency) * ticksPerSecond
        + (now.QuadPart % frequency) * ticksPerSecond / frequency;
}

std::string jsonString(std::wstring_view value) {
    const int length = static_cast<int>(value.size());
    const int bytes = WideCharToMultiByte(CP_UTF8, 0, value.data(), length, nullptr, 0, nullptr, nullptr);
    std::string utf8(bytes, '\0');
    if (bytes > 0) {
        WideCharToMultiByte(CP_UTF8, 0, value.data(), length, utf8.data(), bytes, nullptr, nullptr);
    }
    std::string result = "\"";
    for (const unsigned char c : utf8) {
        if (c == '"' || c == '\\') {
            result += '\\';
            result += static_cast<char>(c);
        } else if (c < 0x20) {
            constexpr char hex[] = "0123456789abcdef";
            result += "\\u00";
            result += hex[c >> 4];
            result += hex[c & 15];
        } else {
            result += static_cast<char>(c);
        }
    }
    return result + '"';
}

void emitPath(const char* event, const wchar_t* path) {
    std::printf("{\"event\":\"%s\",\"path\":%s}\n", event, jsonString(path).c_str());
    std::fflush(stdout);
}

int reportError(const char* message, HRESULT hr = S_OK) {
    std::printf("{\"event\":\"error\",\"message\":\"%s", message);
    if (FAILED(hr)) std::printf("（0x%08lX）", static_cast<unsigned long>(hr));
    std::puts("\"}");
    std::fflush(stdout);
    return 1;
}

struct COMSession {
    const HRESULT status = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
    ~COMSession() { if (SUCCEEDED(status)) CoUninitialize(); }
};

struct MediaSession {
    const HRESULT status = MFStartup(MF_VERSION);
    ~MediaSession() { if (SUCCEEDED(status)) MFShutdown(); }
};

HRESULT audioEnumerator(ComPtr<IMMDeviceEnumerator>& enumerator) {
    return CoCreateInstance(__uuidof(MMDeviceEnumerator), nullptr, CLSCTX_INPROC_SERVER,
                            IID_PPV_ARGS(&enumerator));
}

int listAudio() {
    ComPtr<IMMDeviceEnumerator> enumerator;
    ComPtr<IMMDeviceCollection> devices;
    UINT count = 0;
    if (SUCCEEDED(audioEnumerator(enumerator)) &&
        SUCCEEDED(enumerator->EnumAudioEndpoints(eCapture, DEVICE_STATE_ACTIVE, &devices))) {
        devices->GetCount(&count);
    }
    std::fputs("[{\"id\":\"none\",\"name\":\"不录音\",\"kind\":\"none\"},"
               "{\"id\":\"system\",\"name\":\"系统内录\",\"kind\":\"system\"}", stdout);
    for (UINT i = 0; i < count; ++i) {
        ComPtr<IMMDevice> device;
        LPWSTR rawID = nullptr;
        if (FAILED(devices->Item(i, &device)) || FAILED(device->GetId(&rawID))) continue;
        const std::wstring id(rawID);
        CoTaskMemFree(rawID);

        ComPtr<IPropertyStore> properties;
        PROPVARIANT value{};
        std::wstring name = L"麦克风";
        if (SUCCEEDED(device->OpenPropertyStore(STGM_READ, &properties)) &&
            SUCCEEDED(properties->GetValue(PKEY_Device_FriendlyName, &value)) &&
            value.vt == VT_LPWSTR && value.pwszVal && *value.pwszVal) {
            name = value.pwszVal;
        }
        PropVariantClear(&value);
        std::printf(",{\"id\":%s,\"name\":%s,\"kind\":\"mic\",\"deviceId\":%s}",
                    jsonString(L"mic:" + id).c_str(), jsonString(name).c_str(), jsonString(id).c_str());
    }
    std::puts("]");
    return 0;
}

struct Region {
    int x, y, width, height;
};

bool parseRegion(const wchar_t* text, Region& region) {
    for (int* value : {&region.x, &region.y, &region.width, &region.height}) {
        wchar_t* end;
        errno = 0;
        const long parsed = std::wcstol(text, &end, 10);
        if (text == end || errno == ERANGE || parsed < INT_MIN || parsed > INT_MAX) return false;
        *value = static_cast<int>(parsed);
        if (value == &region.height) return *end == L'\0' && region.width > 0 && region.height > 0;
        if (*end != L',') return false;
        text = end + 1;
    }
    return false;
}

enum class AudioKind { none, system, mic };

struct RecordingOptions {
    const wchar_t* output = nullptr;
    AudioKind audio = AudioKind::none;
    const wchar_t* micID = nullptr;
    std::optional<Region> display;
    std::optional<Region> area;
};

class DesktopCapture {
public:
    Region area{};

    HRESULT open(const RecordingOptions& options) {
        ComPtr<IDXGIFactory1> factory;
        RETURN_FAILED(CreateDXGIFactory1(IID_PPV_ARGS(&factory)));
        const HMONITOR primary = MonitorFromPoint(POINT{}, MONITOR_DEFAULTTOPRIMARY);
        ComPtr<IDXGIAdapter1> adapter;
        for (UINT i = 0;; ++i) {
            HRESULT hr = factory->EnumAdapters1(i, adapter.ReleaseAndGetAddressOf());
            if (hr == DXGI_ERROR_NOT_FOUND) return hr;
            RETURN_FAILED(hr);
            for (UINT j = 0;; ++j) {
                ComPtr<IDXGIOutput> output;
                hr = adapter->EnumOutputs(j, &output);
                if (hr == DXGI_ERROR_NOT_FOUND) break;
                RETURN_FAILED(hr);
                DXGI_OUTPUT_DESC description{};
                RETURN_FAILED(output->GetDesc(&description));
                if (!description.AttachedToDesktop) continue;
                const RECT bounds = description.DesktopCoordinates;
                const int width = bounds.right - bounds.left;
                const int height = bounds.bottom - bounds.top;
                if (options.display) {
                    const Region& display = *options.display;
                    if (bounds.left != display.x || bounds.top != display.y ||
                        width != display.width || height != display.height) continue;
                } else if (description.Monitor != primary) {
                    continue;
                }

                area = options.area.value_or(Region{0, 0, width, height});
                if (area.x < 0 || area.y < 0 || area.x > width - area.width || area.y > height - area.height) {
                    return E_INVALIDARG;
                }
                area.width &= ~1;
                area.height &= ~1;
                if (area.width < 2 || area.height < 2) return E_INVALIDARG;

                ComPtr<IDXGIOutput1> output1;
                ComPtr<ID3D11Device> device;
                RETURN_FAILED(output.As(&output1));
                RETURN_FAILED(D3D11CreateDevice(adapter.Get(), D3D_DRIVER_TYPE_UNKNOWN, nullptr, 0,
                                               nullptr, 0, D3D11_SDK_VERSION, &device, nullptr, &context));
                RETURN_FAILED(output1->DuplicateOutput(device.Get(), &duplication));
                DXGI_OUTDUPL_DESC mode{};
                duplication->GetDesc(&mode);
                rotation = mode.Rotation;
                const UINT x = area.x, y = area.y, w = area.width, h = area.height;
                const UINT right = width, bottom = height;
                // Map the upright selection into the unrotated duplication texture.
                switch (rotation) {
                case DXGI_MODE_ROTATION_ROTATE90: box = {y, right-x-w, 0, y+h, right-x, 1}; break;
                case DXGI_MODE_ROTATION_ROTATE180: box = {right-x-w, bottom-y-h, 0, right-x, bottom-y, 1}; break;
                case DXGI_MODE_ROTATION_ROTATE270: box = {bottom-y-h, x, 0, bottom-y, x+w, 1}; break;
                default: box = {x, y, 0, x+w, y+h, 1}; break;
                }
                D3D11_TEXTURE2D_DESC texture{};
                texture.Width = box.right - box.left;
                texture.Height = box.bottom - box.top;
                texture.MipLevels = texture.ArraySize = texture.SampleDesc.Count = 1;
                texture.Format = DXGI_FORMAT_B8G8R8A8_UNORM;
                texture.Usage = D3D11_USAGE_STAGING;
                texture.CPUAccessFlags = D3D11_CPU_ACCESS_READ;
                desktop.resize(size_t(w) * h * 4);
                return device->CreateTexture2D(&texture, nullptr, &staging);
            }
        }
    }

    HRESULT update(DWORD wait, ComPtr<IMFMediaBuffer>& frame) {
        DXGI_OUTDUPL_FRAME_INFO info{};
        ComPtr<IDXGIResource> resource;
        HRESULT hr = duplication->AcquireNextFrame(wait, &info, &resource);
        if (hr == DXGI_ERROR_WAIT_TIMEOUT) return S_FALSE;
        RETURN_FAILED(hr);
        const bool pointerMoved = info.LastMouseUpdateTime.QuadPart != 0;
        if (pointerMoved) pointer = info.PointerPosition;
        if (info.PointerShapeBufferSize) {
            shape.resize(info.PointerShapeBufferSize);
            UINT bytes = 0;
            hr = duplication->GetFramePointerShape(static_cast<UINT>(shape.size()), shape.data(), &bytes, &shapeInfo);
        }
        const bool desktopChanged = !frame || info.LastPresentTime.QuadPart != 0;
        if (SUCCEEDED(hr) && desktopChanged) {
            ComPtr<ID3D11Texture2D> source;
            hr = resource.As(&source);
            if (SUCCEEDED(hr)) {
                context->CopySubresourceRegion(staging.Get(), 0, 0, 0, 0, source.Get(), 0, &box);
            }
        }
        const HRESULT released = duplication->ReleaseFrame();
        RETURN_FAILED(hr);
        RETURN_FAILED(released);
        if (desktopChanged) RETURN_FAILED(readDesktop());
        if (!desktopChanged && !pointerMoved && !info.PointerShapeBufferSize) return S_FALSE;

        const BYTE* pixels = desktop.data();
        if (pointer.Visible && !shape.empty()) {
            withPointer = desktop;
            drawPointer();
            pixels = withPointer.data();
        }
        return convertFrame(pixels, frame);
    }

private:
    ComPtr<ID3D11DeviceContext> context;
    ComPtr<IDXGIOutputDuplication> duplication;
    ComPtr<ID3D11Texture2D> staging;
    DXGI_MODE_ROTATION rotation{};
    D3D11_BOX box{};
    DXGI_OUTDUPL_POINTER_POSITION pointer{};
    DXGI_OUTDUPL_POINTER_SHAPE_INFO shapeInfo{};
    std::vector<BYTE> shape, desktop, withPointer;

    HRESULT readDesktop() {
        D3D11_MAPPED_SUBRESOURCE map{};
        RETURN_FAILED(context->Map(staging.Get(), 0, D3D11_MAP_READ, 0, &map));
        const int width = area.width, height = area.height;
        const auto* source = static_cast<const BYTE*>(map.pData);
        for (int y = 0; y < height; ++y) {
            BYTE* row = desktop.data() + size_t(y) * width * 4;
            if (rotation <= DXGI_MODE_ROTATION_IDENTITY) {
                std::memcpy(row, source + size_t(y) * map.RowPitch, size_t(width) * 4);
                continue;
            }
            for (int x = 0; x < width; ++x) {
                int sx = height - 1 - y, sy = x; // 270°
                if (rotation == DXGI_MODE_ROTATION_ROTATE90) {
                    sx = y;
                    sy = width - 1 - x;
                } else if (rotation == DXGI_MODE_ROTATION_ROTATE180) {
                    sx = width - 1 - x;
                    sy = height - 1 - y;
                }
                std::memcpy(row + x * 4, source + size_t(sy) * map.RowPitch + sx * 4, 4);
            }
        }
        context->Unmap(staging.Get(), 0);
        return S_OK;
    }

    void drawPointer() {
        const int left = pointer.Position.x - area.x;
        const int top = pointer.Position.y - area.y;
        const bool monochrome = shapeInfo.Type == DXGI_OUTDUPL_POINTER_SHAPE_TYPE_MONOCHROME;
        const int height = static_cast<int>(monochrome ? shapeInfo.Height / 2 : shapeInfo.Height);
        const int width = static_cast<int>(shapeInfo.Width);
        for (int y = std::max(0, -top); y < std::min(height, area.height - top); ++y) {
            BYTE* row = withPointer.data() + size_t(top + y) * area.width * 4;
            const BYTE* cursor = shape.data() + size_t(y) * shapeInfo.Pitch;
            for (int x = std::max(0, -left); x < std::min(width, area.width - left); ++x) {
                BYTE* pixel = row + (left + x) * 4;
                if (monochrome) {
                    const BYTE bit = 0x80 >> (x % 8);
                    const BYTE andMask = (cursor[x / 8] & bit) ? 255 : 0;
                    const BYTE xorMask = (cursor[size_t(height) * shapeInfo.Pitch + x / 8] & bit) ? 255 : 0;
                    for (int c = 0; c < 3; ++c) pixel[c] = (pixel[c] & andMask) ^ xorMask;
                } else if (shapeInfo.Type == DXGI_OUTDUPL_POINTER_SHAPE_TYPE_MASKED_COLOR) {
                    const BYTE* color = cursor + x * 4;
                    for (int c = 0; c < 3; ++c) pixel[c] = color[3] ? pixel[c] ^ color[c] : color[c];
                } else {
                    const BYTE* color = cursor + x * 4;
                    for (int c = 0; c < 3; ++c) {
                        pixel[c] = (color[c] * color[3] + pixel[c] * (255 - color[3]) + 127) / 255;
                    }
                }
            }
        }
    }

    HRESULT convertFrame(const BYTE* pixels, ComPtr<IMFMediaBuffer>& frame) {
        const int width = area.width, height = area.height;
        const DWORD size = width * height * 3 / 2;
        ComPtr<IMFMediaBuffer> buffer;
        RETURN_FAILED(MFCreateMemoryBuffer(size, &buffer));
        BYTE* data;
        RETURN_FAILED(buffer->Lock(&data, nullptr, nullptr));

        // BT.709 limited range, with one averaged UV pair per 2×2 block.
        const auto luma = [](const BYTE* p) -> BYTE {
            return ((47*p[2] + 157*p[1] + 16*p[0] + 128) >> 8) + 16;
        };
        BYTE* uv = data + width * height;
        for (int y = 0; y < height; y += 2) {
            BYTE* y0 = data + y * width;
            BYTE* y1 = y0 + width;
            const BYTE* row0 = pixels + size_t(y) * width * 4;
            const BYTE* row1 = row0 + width * 4;
            for (int x = 0; x < width; x += 2) {
                const BYTE* a = row0 + x * 4;
                const BYTE* b = row1 + x * 4;
                y0[x] = luma(a);
                y0[x+1] = luma(a+4);
                y1[x] = luma(b);
                y1[x+1] = luma(b+4);
                const int blue = a[0] + a[4] + b[0] + b[4];
                const int green = a[1] + a[5] + b[1] + b[5];
                const int red = a[2] + a[6] + b[2] + b[6];
                *uv++ = ((112*blue - 87*green - 26*red + 512) >> 10) + 128;
                *uv++ = ((112*red - 102*green - 10*blue + 512) >> 10) + 128;
            }
        }
        RETURN_FAILED(buffer->Unlock());
        RETURN_FAILED(buffer->SetCurrentLength(size));
        frame = std::move(buffer);
        return S_OK;
    }
};

HRESULT writeSample(IMFSinkWriter* writer, DWORD stream, IMFMediaBuffer* buffer,
                    LONGLONG timestamp, LONGLONG duration) {
    ComPtr<IMFSample> sample;
    RETURN_FAILED(MFCreateSample(&sample));
    RETURN_FAILED(sample->AddBuffer(buffer));
    RETURN_FAILED(sample->SetSampleTime(timestamp));
    RETURN_FAILED(sample->SetSampleDuration(duration));
    return writer->WriteSample(stream, sample.Get());
}

class AudioCapture {
public:
    HRESULT open(const RecordingOptions& options) {
        if (options.audio == AudioKind::none) return S_OK;
        const bool loopback = options.audio == AudioKind::system;
        ComPtr<IMMDeviceEnumerator> enumerator;
        RETURN_FAILED(audioEnumerator(enumerator));
        ComPtr<IMMDevice> endpoint;
        if (!loopback && options.micID && *options.micID) {
            DWORD state = 0;
            if (FAILED(enumerator->GetDevice(options.micID, &endpoint)) ||
                FAILED(endpoint->GetState(&state)) || state != DEVICE_STATE_ACTIVE) {
                endpoint.Reset();
            }
        }
        if (!endpoint) {
            RETURN_FAILED(enumerator->GetDefaultAudioEndpoint(loopback ? eRender : eCapture, eConsole, &endpoint));
        }
        RETURN_FAILED(endpoint->Activate(__uuidof(IAudioClient), CLSCTX_INPROC_SERVER, nullptr,
                                        reinterpret_cast<void**>(client.GetAddressOf())));
        const DWORD flags = AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM | AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY
            | (loopback ? AUDCLNT_STREAMFLAGS_LOOPBACK : 0);
        // The audio engine resamples and downmixes the endpoint's native format.
        WAVEFORMATEX format{WAVE_FORMAT_PCM, channels, sampleRate, sampleRate * audioBlock, audioBlock, 16, 0};
        RETURN_FAILED(client->Initialize(AUDCLNT_SHAREMODE_SHARED, flags, ticksPerSecond, 0, &format, nullptr));
        return client->GetService(IID_PPV_ARGS(&capture));
    }

    HRESULT start(LONGLONG startTime) {
        epoch = startTime;
        return client ? client->Start() : S_OK;
    }

    HRESULT stop() {
        return client ? client->Stop() : S_OK;
    }

    HRESULT collect() {
        if (!capture) return S_OK;
        for (;;) {
            UINT32 frames;
            RETURN_FAILED(capture->GetNextPacketSize(&frames));
            if (frames == 0) return S_OK;
            BYTE* data;
            DWORD flags;
            UINT64 timestamp;
            const HRESULT hr = capture->GetBuffer(&data, &frames, &flags, nullptr, &timestamp);
            if (hr == AUDCLNT_S_BUFFER_EMPTY) return S_OK;
            RETURN_FAILED(hr);

            LONGLONG first;
            if (flags & AUDCLNT_BUFFERFLAGS_TIMESTAMP_ERROR) {
                first = packetEnd.value_or((clockNow() - epoch) * sampleRate / ticksPerSecond - frames);
            } else {
                // WASAPI reports the QPC at the start of the packet, already in 100 ns units.
                first = (static_cast<LONGLONG>(timestamp) - epoch) * sampleRate / ticksPerSecond;
                if (packetEnd && !(flags & AUDCLNT_BUFFERFLAGS_DATA_DISCONTINUITY) &&
                    std::abs(first - *packetEnd) <= sampleRate / 500) {
                    first = *packetEnd;
                }
            }
            packetEnd = first + frames;
            if (!(flags & AUDCLNT_BUFFERFLAGS_SILENT) && *packetEnd > written) {
                // Trim overlap when the device clock moves relative to QPC.
                const LONGLONG begin = std::max({first, written, packets.empty() ? written : packets.back().end()});
                if (*packetEnd > begin) {
                    const BYTE* aligned = data + (begin - first) * audioBlock;
                    const BYTE* end = data + size_t(frames) * audioBlock;
                    packets.push_back({begin, std::vector<BYTE>(aligned, end)});
                }
            }
            RETURN_FAILED(capture->ReleaseBuffer(frames));
        }
    }

    HRESULT writeThrough(IMFSinkWriter* writer, DWORD stream, LONGLONG elapsed, bool final) {
        if (!capture) return S_OK;
        const LONGLONG limit = elapsed * sampleRate / ticksPerSecond;
        constexpr LONGLONG chunk = sampleRate / 50; // 20 ms
        while (written < limit && (final || limit - written >= chunk)) {
            const LONGLONG end = std::min(limit, written + chunk);
            const DWORD bytes = static_cast<DWORD>(end - written) * audioBlock;
            ComPtr<IMFMediaBuffer> buffer;
            RETURN_FAILED(MFCreateMemoryBuffer(bytes, &buffer));
            BYTE* pcm;
            RETURN_FAILED(buffer->Lock(&pcm, nullptr, nullptr));
            std::memset(pcm, 0, bytes);
            // A loopback endpoint may deliver no packets at all while it is idle.
            while (!packets.empty() && packets.front().first < end) {
                const Packet& packet = packets.front();
                const LONGLONG begin = std::max(written, packet.first);
                const LONGLONG finish = std::min(end, packet.end());
                if (finish > begin) {
                    std::memcpy(pcm + (begin - written) * audioBlock,
                                packet.bytes.data() + (begin - packet.first) * audioBlock,
                                (finish - begin) * audioBlock);
                }
                if (packet.end() > end) break;
                packets.pop_front();
            }
            RETURN_FAILED(buffer->Unlock());
            RETURN_FAILED(buffer->SetCurrentLength(bytes));
            const LONGLONG timestamp = written * ticksPerSecond / sampleRate;
            const LONGLONG duration = end * ticksPerSecond / sampleRate - timestamp;
            RETURN_FAILED(writeSample(writer, stream, buffer.Get(), timestamp, duration));
            written = end;
        }
        return S_OK;
    }

private:
    struct Packet {
        LONGLONG first;
        std::vector<BYTE> bytes;
        LONGLONG end() const { return first + static_cast<LONGLONG>(bytes.size() / audioBlock); }
    };
    ComPtr<IAudioClient> client;
    ComPtr<IAudioCaptureClient> capture;
    LONGLONG epoch = 0, written = 0;
    std::optional<LONGLONG> packetEnd;
    std::deque<Packet> packets;
};

HRESULT createWriter(const RecordingOptions& options, const Region& area, bool hardware,
                     ComPtr<IMFSinkWriter>& writer, DWORD& videoStream, DWORD& audioStream) {
    ComPtr<IMFAttributes> attributes;
    RETURN_FAILED(MFCreateAttributes(&attributes, 2));
    RETURN_FAILED(attributes->SetGUID(MF_TRANSCODE_CONTAINERTYPE, MFTranscodeContainerType_MPEG4));
    RETURN_FAILED(attributes->SetUINT32(MF_READWRITE_ENABLE_HARDWARE_TRANSFORMS, hardware));
    RETURN_FAILED(MFCreateSinkWriterFromURL(options.output, nullptr, attributes.Get(),
                                           writer.ReleaseAndGetAddressOf()));

    for (const bool output : {true, false}) {
        ComPtr<IMFMediaType> type;
        RETURN_FAILED(MFCreateMediaType(&type));
        RETURN_FAILED(type->SetGUID(MF_MT_MAJOR_TYPE, MFMediaType_Video));
        RETURN_FAILED(type->SetGUID(MF_MT_SUBTYPE, output ? MFVideoFormat_H264 : MFVideoFormat_NV12));
        RETURN_FAILED(MFSetAttributeSize(type.Get(), MF_MT_FRAME_SIZE, area.width, area.height));
        RETURN_FAILED(MFSetAttributeRatio(type.Get(), MF_MT_FRAME_RATE, frameRate, 1));
        RETURN_FAILED(MFSetAttributeRatio(type.Get(), MF_MT_PIXEL_ASPECT_RATIO, 1, 1));
        RETURN_FAILED(type->SetUINT32(MF_MT_INTERLACE_MODE, MFVideoInterlace_Progressive));
        RETURN_FAILED(type->SetUINT32(MF_MT_YUV_MATRIX, MFVideoTransferMatrix_BT709));
        RETURN_FAILED(type->SetUINT32(MF_MT_VIDEO_NOMINAL_RANGE, MFNominalRange_16_235));
        if (output) {
            const UINT32 bitrate = std::clamp<UINT32>(area.width * area.height * 4, 600'000, 32'000'000);
            RETURN_FAILED(type->SetUINT32(MF_MT_AVG_BITRATE, bitrate));
            RETURN_FAILED(writer->AddStream(type.Get(), &videoStream));
        } else {
            RETURN_FAILED(type->SetUINT32(MF_MT_DEFAULT_STRIDE, area.width));
            RETURN_FAILED(writer->SetInputMediaType(videoStream, type.Get(), nullptr));
        }
    }

    if (options.audio != AudioKind::none) {
        for (const bool output : {true, false}) {
            ComPtr<IMFMediaType> type;
            RETURN_FAILED(MFCreateMediaType(&type));
            RETURN_FAILED(type->SetGUID(MF_MT_MAJOR_TYPE, MFMediaType_Audio));
            RETURN_FAILED(type->SetGUID(MF_MT_SUBTYPE, output ? MFAudioFormat_AAC : MFAudioFormat_PCM));
            RETURN_FAILED(type->SetUINT32(MF_MT_AUDIO_BITS_PER_SAMPLE, 16));
            RETURN_FAILED(type->SetUINT32(MF_MT_AUDIO_SAMPLES_PER_SECOND, sampleRate));
            RETURN_FAILED(type->SetUINT32(MF_MT_AUDIO_NUM_CHANNELS, channels));
            RETURN_FAILED(type->SetUINT32(MF_MT_AUDIO_AVG_BYTES_PER_SECOND, output ? 16'000 : sampleRate * audioBlock));
            if (output) {
                RETURN_FAILED(type->SetUINT32(MF_MT_AAC_PAYLOAD_TYPE, 0));
                RETURN_FAILED(writer->AddStream(type.Get(), &audioStream));
            } else {
                RETURN_FAILED(type->SetUINT32(MF_MT_AUDIO_BLOCK_ALIGNMENT, audioBlock));
                RETURN_FAILED(writer->SetInputMediaType(audioStream, type.Get(), nullptr));
            }
        }
    }
    return writer->BeginWriting();
}

int record(const RecordingOptions& options) {
    SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2);
    DesktopCapture desktop;
    HRESULT hr = desktop.open(options);
    if (FAILED(hr)) {
        if (hr == DXGI_ERROR_NOT_FOUND) return reportError("所选屏幕已不可用");
        if (hr == E_INVALIDARG) return reportError("录屏选区无效");
        return reportError("无法采集所选屏幕", hr);
    }
    AudioCapture audio;
    hr = audio.open(options);
    if (FAILED(hr)) {
        return reportError(options.audio == AudioKind::system ? "无法打开系统内录" : "无法打开麦克风", hr);
    }

    ComPtr<IMFMediaBuffer> frame;
    const LONGLONG deadline = clockNow() + 4 * ticksPerSecond;
    while (!frame && clockNow() < deadline) {
        hr = desktop.update(100, frame);
        if (FAILED(hr)) return reportError("无法读取屏幕画面", hr);
    }
    if (!frame) return reportError("等待屏幕画面超时");

    // Standard input can remain open when a capture fails. The reader owns
    // only this timestamp and is reclaimed with the helper process on exit.
    auto stopTime = std::make_shared<std::atomic<LONGLONG>>(0);
    std::thread([stopTime] {
        char buffer[64];
        std::string line;
        DWORD read = 0;
        const HANDLE input = GetStdHandle(STD_INPUT_HANDLE);
        while (ReadFile(input, buffer, sizeof(buffer), &read, nullptr) && read != 0) {
            for (DWORD i = 0; i < read; ++i) {
                const char c = buffer[i];
                if (c == '\n') {
                    if (line == "stop") {
                        stopTime->store(clockNow());
                        return;
                    }
                    line.clear();
                } else if (c != '\r' && line.size() <= 4) {
                    line += c;
                }
            }
        }
        stopTime->store(clockNow());
    }).detach();

    ComPtr<IMFSinkWriter> writer;
    DWORD videoStream = 0, audioStream = 0;
    const auto frameTime = [](LONGLONG index) { return index * ticksPerSecond / frameRate; };
    for (const bool hardware : {true, false}) {
        hr = createWriter(options, desktop.area, hardware, writer, videoStream, audioStream);
        if (SUCCEEDED(hr)) hr = writeSample(writer.Get(), videoStream, frame.Get(), 0, frameTime(1));
        if (SUCCEEDED(hr)) break;
        writer.Reset();
    }
    if (FAILED(hr)) return reportError("无法初始化 MP4 编码，请确认系统已启用媒体功能", hr);

    const LONGLONG start = clockNow();
    hr = audio.start(start);
    if (FAILED(hr)) return reportError("无法开始采集音频", hr);
    emitPath("started", options.output);

    LONGLONG index = 1;
    const char* error = nullptr;
    LONGLONG elapsed;
    for (;;) {
        const LONGLONG stopped = stopTime->load();
        elapsed = std::max<LONGLONG>(0, (stopped ? stopped : clockNow()) - start);
        hr = audio.collect();
        if (FAILED(hr)) {
            error = "音频设备已断开或无法读取";
            break;
        }

        if (frameTime(index) < elapsed) {
            if (!stopped) {
                hr = desktop.update(0, frame);
                if (FAILED(hr)) {
                    error = hr == DXGI_ERROR_ACCESS_LOST ? "屏幕状态已变化，录制已停止" : "无法读取屏幕画面";
                    break;
                }
            }
            // Reuse the frame after a DXGI timeout. If encoding runs behind,
            // cover the missed ticks with one longer sample.
            const LONGLONG next = (elapsed * frameRate + ticksPerSecond - 1) / ticksPerSecond;
            hr = writeSample(writer.Get(), videoStream, frame.Get(), frameTime(index),
                             frameTime(next) - frameTime(index));
            if (FAILED(hr)) {
                error = "无法写入录屏画面";
                break;
            }
            index = next;
        }

        // Leave room for packets that WASAPI delivers after their capture time.
        constexpr LONGLONG audioDelay = ticksPerSecond / 10;
        const LONGLONG audioUntil = stopped ? std::max(elapsed, frameTime(1))
                                           : std::max<LONGLONG>(0, elapsed - audioDelay);
        hr = audio.writeThrough(writer.Get(), audioStream, audioUntil, stopped != 0);
        if (FAILED(hr)) {
            error = "无法写入录屏音频";
            break;
        }
        if (stopped) break;
        Sleep(3);
    }
    const HRESULT audioStopped = audio.stop();
    const HRESULT finalized = writer->Finalize();
    if (error) return reportError(error, hr);
    if (FAILED(audioStopped)) return reportError("无法停止音频采集", audioStopped);
    if (FAILED(finalized)) return reportError("无法保存录屏文件", finalized);
    emitPath("stopped", options.output);
    return 0;
}

HRESULT thumbnail(const wchar_t* input, const wchar_t* output, UINT32 maxWidth) {
    ComPtr<IMFAttributes> attributes;
    RETURN_FAILED(MFCreateAttributes(&attributes, 1));
    RETURN_FAILED(attributes->SetUINT32(MF_SOURCE_READER_ENABLE_VIDEO_PROCESSING, TRUE));
    ComPtr<IMFSourceReader> reader;
    RETURN_FAILED(MFCreateSourceReaderFromURL(input, attributes.Get(), &reader));
    constexpr DWORD video = MF_SOURCE_READER_FIRST_VIDEO_STREAM;
    RETURN_FAILED(reader->SetStreamSelection(MF_SOURCE_READER_ALL_STREAMS, FALSE));
    RETURN_FAILED(reader->SetStreamSelection(video, TRUE));
    ComPtr<IMFMediaType> type;
    RETURN_FAILED(MFCreateMediaType(&type));
    RETURN_FAILED(type->SetGUID(MF_MT_MAJOR_TYPE, MFMediaType_Video));
    RETURN_FAILED(type->SetGUID(MF_MT_SUBTYPE, MFVideoFormat_RGB32));
    RETURN_FAILED(reader->SetCurrentMediaType(video, nullptr, type.Get()));

    ComPtr<IMFSample> sample;
    while (!sample) {
        DWORD flags;
        RETURN_FAILED(reader->ReadSample(video, 0, nullptr, &flags, nullptr, &sample));
        if (flags & MF_SOURCE_READERF_ENDOFSTREAM) return E_FAIL;
    }
    RETURN_FAILED(reader->GetCurrentMediaType(video, type.ReleaseAndGetAddressOf()));
    UINT32 width, height;
    RETURN_FAILED(MFGetAttributeSize(type.Get(), MF_MT_FRAME_SIZE, &width, &height));
    ComPtr<IMFMediaBuffer> buffer;
    RETURN_FAILED(sample->ConvertToContiguousBuffer(&buffer));

    const UINT stride = width * 4;
    std::vector<BYTE> pixels(size_t(stride) * height);
    ComPtr<IMF2DBuffer> buffer2D;
    BYTE* first;
    LONG pitch;
    if (SUCCEEDED(buffer.As(&buffer2D))) {
        RETURN_FAILED(buffer2D->Lock2D(&first, &pitch));
    } else {
        UINT32 storedStride;
        if (SUCCEEDED(type->GetUINT32(MF_MT_DEFAULT_STRIDE, &storedStride))) {
            pitch = static_cast<LONG>(storedStride);
        } else {
            RETURN_FAILED(MFGetStrideForBitmapInfoHeader(MFVideoFormat_RGB32.Data1, width, &pitch));
        }
        DWORD length;
        RETURN_FAILED(buffer->Lock(&first, nullptr, &length));
        if (static_cast<UINT>(std::abs(pitch)) < stride ||
            size_t(std::abs(pitch)) * (height - 1) + stride > length) {
            buffer->Unlock();
            return E_FAIL;
        }
        if (pitch < 0) first += size_t(-pitch) * (height - 1);
    }
    for (UINT y = 0; y < height; ++y) {
        std::memcpy(pixels.data() + size_t(y) * stride, first + static_cast<ptrdiff_t>(y) * pitch, stride);
    }
    if (buffer2D) {
        RETURN_FAILED(buffer2D->Unlock2D());
    } else {
        RETURN_FAILED(buffer->Unlock());
    }

    ComPtr<IWICImagingFactory> factory;
    RETURN_FAILED(CoCreateInstance(CLSID_WICImagingFactory, nullptr, CLSCTX_INPROC_SERVER, IID_PPV_ARGS(&factory)));
    ComPtr<IWICBitmap> bitmap;
    RETURN_FAILED(factory->CreateBitmapFromMemory(width, height, GUID_WICPixelFormat32bppBGR, stride,
                                                 static_cast<UINT>(pixels.size()), pixels.data(), &bitmap));
    ComPtr<IWICBitmapSource> image = bitmap;
    if (width > maxWidth) {
        height = std::max(1u, static_cast<UINT>(UINT64(height) * maxWidth / width));
        width = maxWidth;
        ComPtr<IWICBitmapScaler> scaler;
        RETURN_FAILED(factory->CreateBitmapScaler(&scaler));
        RETURN_FAILED(scaler->Initialize(bitmap.Get(), width, height, WICBitmapInterpolationModeFant));
        image = scaler;
    }

    ComPtr<IStream> stream;
    if (output) {
        ComPtr<IWICStream> file;
        RETURN_FAILED(factory->CreateStream(&file));
        RETURN_FAILED(file->InitializeFromFilename(output, GENERIC_WRITE));
        stream = file;
    } else {
        RETURN_FAILED(CreateStreamOnHGlobal(nullptr, TRUE, &stream));
    }
    ComPtr<IWICBitmapEncoder> encoder;
    RETURN_FAILED(factory->CreateEncoder(GUID_ContainerFormatPng, nullptr, &encoder));
    RETURN_FAILED(encoder->Initialize(stream.Get(), WICBitmapEncoderNoCache));
    ComPtr<IWICBitmapFrameEncode> frame;
    RETURN_FAILED(encoder->CreateNewFrame(&frame, nullptr));
    RETURN_FAILED(frame->Initialize(nullptr));
    RETURN_FAILED(frame->SetSize(width, height));
    WICPixelFormatGUID format = GUID_WICPixelFormat24bppBGR;
    RETURN_FAILED(frame->SetPixelFormat(&format));
    ComPtr<IWICFormatConverter> converter;
    RETURN_FAILED(factory->CreateFormatConverter(&converter));
    RETURN_FAILED(converter->Initialize(image.Get(), format, WICBitmapDitherTypeNone, nullptr, 0,
                                       WICBitmapPaletteTypeCustom));
    RETURN_FAILED(frame->WriteSource(converter.Get(), nullptr));
    RETURN_FAILED(frame->Commit());
    RETURN_FAILED(encoder->Commit());

    if (!output) {
        HGLOBAL storage;
        STATSTG info{};
        RETURN_FAILED(GetHGlobalFromStream(stream.Get(), &storage));
        RETURN_FAILED(stream->Stat(&info, STATFLAG_NONAME));
        const void* data = GlobalLock(storage);
        if (!data) return E_FAIL;
        const size_t size = static_cast<size_t>(info.cbSize.QuadPart);
        _setmode(_fileno(stdout), _O_BINARY);
        const size_t written = std::fwrite(data, 1, size, stdout);
        GlobalUnlock(storage);
        if (written != size || std::fflush(stdout) != 0) return E_FAIL;
    }
    return S_OK;
}

} // namespace

int wmain(int argc, wchar_t* argv[]) {
    if (argc < 2) return reportError("缺少录屏命令");
    const std::wstring_view command = argv[1];
    COMSession com;
    if (FAILED(com.status)) return reportError("无法初始化 Windows 组件", com.status);
    if (command == L"list-audio" && argc == 2) return listAudio();
    if (command != L"record" && command != L"thumbnail") return reportError("录屏命令无效");
    if (argc % 2 != 0) return reportError("录屏命令缺少参数");

    RecordingOptions options;
    const wchar_t* input = nullptr;
    UINT32 maxWidth = 440;
    for (int i = 2; i < argc; i += 2) {
        const std::wstring_view flag = argv[i];
        const wchar_t* value = argv[i+1];
        if (flag == L"--output" && *value) {
            options.output = value;
        } else if (command == L"record" && (flag == L"--display-rect" || flag == L"--rect")) {
            Region region{};
            if (!parseRegion(value, region)) return reportError("录屏区域参数无效");
            (flag == L"--rect" ? options.area : options.display) = region;
        } else if (command == L"record" && flag == L"--audio") {
            if (std::wstring_view(value) == L"system") options.audio = AudioKind::system;
            else if (std::wstring_view(value) == L"mic") options.audio = AudioKind::mic;
            else if (std::wstring_view(value) == L"none") options.audio = AudioKind::none;
            else return reportError("录音来源无效");
        } else if (command == L"record" && flag == L"--mic-id") {
            options.micID = value;
        } else if (command == L"thumbnail" && flag == L"--input" && *value) {
            input = value;
        } else if (command == L"thumbnail" && flag == L"--max-width") {
            wchar_t* end;
            errno = 0;
            const long width = std::wcstol(value, &end, 10);
            if (end == value || *end || errno == ERANGE || width <= 0) return reportError("缩略图宽度无效");
            maxWidth = static_cast<UINT32>(width);
        } else {
            return reportError("录屏命令参数无效");
        }
    }
    if (command == L"record" && !options.output) return reportError("缺少录屏保存路径");
    if (command == L"thumbnail" && !input) return reportError("缺少录屏文件路径");

    MediaSession media;
    if (FAILED(media.status)) return reportError("无法启用 Windows 媒体功能", media.status);
    if (command == L"record") return record(options);
    const HRESULT hr = thumbnail(input, options.output, maxWidth);
    return FAILED(hr) ? reportError("无法生成录屏缩略图", hr) : 0;
}
