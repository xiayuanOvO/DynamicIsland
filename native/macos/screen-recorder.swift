import AppKit
import AVFoundation
import CoreMedia
import Foundation
import ScreenCaptureKit

struct AudioOption: Codable {
    let id: String
    let name: String
    let kind: String
    let deviceId: String?
}

struct EventMessage: Codable {
    let event: String
    let message: String?
    let path: String?
}

// All writes come from the command's single lifecycle task.
func writeOutput(_ data: Data) -> Bool {
    data.withUnsafeBytes { bytes in
        guard let base = bytes.baseAddress else { return true }
        var offset = 0
        while offset < bytes.count {
            let n = Darwin.write(STDOUT_FILENO, base.advanced(by: offset), bytes.count - offset)
            if n < 0 && errno == EINTR { continue }
            guard n > 0 else { return false }
            offset += n
        }
        return true
    }
}

@discardableResult
func emitEvent(_ event: String, message: String? = nil, path: String? = nil) -> Bool {
    let payload = EventMessage(event: event, message: message, path: path)
    guard var data = try? JSONEncoder().encode(payload) else { return false }
    data.append(0x0a)
    return writeOutput(data)
}

func listAudioSources() {
    var options: [AudioOption] = [
        AudioOption(id: "none", name: "不录音", kind: "none", deviceId: nil),
    ]
    if #available(macOS 13.0, *) {
        options.append(AudioOption(id: "system", name: "系统内录", kind: "system", deviceId: nil))
    }
    let deviceTypes: [AVCaptureDevice.DeviceType]
    if #available(macOS 14.0, *) {
        deviceTypes = [.microphone, .external]
    } else {
        deviceTypes = [.builtInMicrophone, .externalUnknown]
    }
    let discovery = AVCaptureDevice.DiscoverySession(
        deviceTypes: deviceTypes,
        mediaType: .audio,
        position: .unspecified
    )
    var seen = Set<String>()
    for device in discovery.devices {
        let uid = device.uniqueID
        if uid.isEmpty || seen.contains(uid) {
            continue
        }
        seen.insert(uid)
        let name = device.localizedName.trimmingCharacters(in: .whitespacesAndNewlines)
        if name.isEmpty {
            continue
        }
        options.append(AudioOption(id: "mic:" + uid, name: name, kind: "mic", deviceId: uid))
    }
    if var data = try? JSONEncoder().encode(options) {
        data.append(0x0a)
        if !writeOutput(data) { exit(1) }
    }
}

struct RecordArgs {
    var displayID: UInt32 = 0
    var rect: CGRect? = nil
    var audioMode: String = "none"
    var micID: String = ""
    var outputPath: String = ""
    var excludePID: Int32 = 0
}

func parseRecordArgs(_ args: [String]) -> RecordArgs? {
    var result = RecordArgs()
    var i = 0
    while i < args.count {
        let key = args[i]
        guard i + 1 < args.count else { return nil }
        let val = args[i + 1]
        i += 2
        switch key {
        case "--display":
            result.displayID = UInt32(val) ?? 0
        case "--rect":
            let parts = val.split(separator: ",").compactMap { Double($0) }
            if parts.count == 4, parts[2] > 1, parts[3] > 1 {
                result.rect = CGRect(x: parts[0], y: parts[1], width: parts[2], height: parts[3])
            }
        case "--audio":
            result.audioMode = val
        case "--mic-id":
            result.micID = val
        case "--output":
            result.outputPath = val
        case "--exclude-pid":
            result.excludePID = Int32(val) ?? 0
        default:
            break
        }
    }
    guard !result.outputPath.isEmpty else { return nil }
    return result
}

func backingScaleFactor(for displayID: CGDirectDisplayID) -> CGFloat {
    for screen in NSScreen.screens {
        if let num = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber,
           num.uint32Value == displayID {
            return max(1.0, screen.backingScaleFactor)
        }
    }
    return max(1.0, NSScreen.main?.backingScaleFactor ?? 2.0)
}

func evenDimension(_ value: CGFloat, minimum: Int = 2, maximum: Int = 3840) -> Int {
    let clamped = max(minimum, min(maximum, Int(round(value))))
    return clamped % 2 == 0 ? clamped : max(minimum, clamped - 1)
}

final class ScreenRecorder: NSObject, @unchecked Sendable, SCStreamOutput, SCStreamDelegate, AVCaptureAudioDataOutputSampleBufferDelegate {
    private let args: RecordArgs
    private let writeQueue = DispatchQueue(label: "org.dynamicisland.screen-recorder.write")

    private var writer: AVAssetWriter?
    private var videoInput: AVAssetWriterInput?
    private var audioInput: AVAssetWriterInput?
    private var stream: SCStream?
    private var micSession: AVCaptureSession?

    private var sessionStarted = false
    private var firstVideoPTS: CMTime = .invalid
    private var stopping = false
    private let stopRequests = AsyncStream<String?>.makeStream()

    private var stopRequested: Bool { writeQueue.sync { stopping } }

    init(args: RecordArgs) {
        self.args = args
        super.init()
    }

    // Only this task starts and stops capture. Callbacks just request a stop.
    func run() async throws {
        try await start()
        if !stopRequested { micSession?.startRunning() }
        if !stopRequested && !emitEvent("started", path: args.outputPath) {
            requestStop()
        }
        for await error in stopRequests.stream {
            await stop(error: error)
            return
        }
    }

    private func start() async throws {
        if args.audioMode == "mic" {
            let granted = await requestMicrophonePermission()
            if !granted {
                throw NSError(
                    domain: "ScreenRecorder",
                    code: 2,
                    userInfo: [NSLocalizedDescriptionKey: "需要麦克风权限，请在「系统设置 → 隐私与安全性 → 麦克风」中允许"]
                )
            }
        }

        if stopRequested { return }
        let content: SCShareableContent
        do {
            content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
        } catch {
            throw NSError(
                domain: "ScreenRecorder",
                code: 1,
                userInfo: [NSLocalizedDescriptionKey: "需要屏幕录制权限，请在「系统设置 → 隐私与安全性 → 屏幕录制」中允许后重试"]
            )
        }

        if stopRequested { return }
        guard let display = content.displays.first(where: { args.displayID != 0 && $0.displayID == args.displayID })
                ?? content.displays.first else {
            throw NSError(
                domain: "ScreenRecorder",
                code: 3,
                userInfo: [NSLocalizedDescriptionKey: "未找到可录制的显示器"]
            )
        }

        let excludedWindows: [SCWindow]
        if args.excludePID > 0 {
            let excludedTitles: Set<String> = ["正在录屏", "录屏准备", "录屏工具条", "录屏边框"]
            excludedWindows = content.windows.filter { win in
                guard win.owningApplication?.processID == args.excludePID else { return false }
                if let title = win.title, excludedTitles.contains(title) {
                    return true
                }
                return false
            }
        } else {
            excludedWindows = []
        }

        let filter = SCContentFilter(display: display, excludingWindows: excludedWindows)
        let scale = backingScaleFactor(for: display.displayID)

        let displayBounds = CGRect(x: 0, y: 0, width: CGFloat(display.width), height: CGFloat(display.height))
        var sourceRect = displayBounds
        if let requested = args.rect {
            let intersected = requested.intersection(displayBounds)
            if intersected.width >= 2 && intersected.height >= 2 {
                sourceRect = intersected
            }
        }

        let outWidth = evenDimension(sourceRect.width * scale)
        let outHeight = evenDimension(sourceRect.height * scale)

        let config = SCStreamConfiguration()
        config.sourceRect = sourceRect
        config.width = outWidth
        config.height = outHeight
        config.pixelFormat = kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange
        config.showsCursor = true
        config.minimumFrameInterval = CMTime(value: 1, timescale: 60)
        config.queueDepth = 5

        let recordSystemAudio: Bool
        if #available(macOS 13.0, *), args.audioMode == "system" {
            config.capturesAudio = true
            config.excludesCurrentProcessAudio = true
            config.sampleRate = 48000
            config.channelCount = 2
            recordSystemAudio = true
        } else {
            recordSystemAudio = false
        }

        let recordMic = args.audioMode == "mic"
        let outputURL = URL(fileURLWithPath: args.outputPath)
        try? FileManager.default.removeItem(at: outputURL)

        let writer = try AVAssetWriter(outputURL: outputURL, fileType: .mp4)
        let bitRate = max(4_000_000, min(20_000_000, outWidth * outHeight * 6))
        let videoSettings: [String: Any] = [
            AVVideoCodecKey: AVVideoCodecType.h264,
            AVVideoWidthKey: outWidth,
            AVVideoHeightKey: outHeight,
            AVVideoCompressionPropertiesKey: [
                AVVideoAverageBitRateKey: bitRate,
                AVVideoProfileLevelKey: AVVideoProfileLevelH264HighAutoLevel,
                AVVideoMaxKeyFrameIntervalKey: 60,
            ],
        ]
        let videoInput = AVAssetWriterInput(mediaType: .video, outputSettings: videoSettings)
        videoInput.expectsMediaDataInRealTime = true
        guard writer.canAdd(videoInput) else {
            throw NSError(domain: "ScreenRecorder", code: 4, userInfo: [NSLocalizedDescriptionKey: "无法初始化视频编码器"])
        }
        writer.add(videoInput)

        var audioInput: AVAssetWriterInput? = nil
        if recordSystemAudio || recordMic {
            let channels = recordSystemAudio ? 2 : 1
            let audioSettings: [String: Any] = [
                AVFormatIDKey: kAudioFormatMPEG4AAC,
                AVSampleRateKey: 48000,
                AVNumberOfChannelsKey: channels,
                AVEncoderBitRateKey: 128_000,
            ]
            let input = AVAssetWriterInput(mediaType: .audio, outputSettings: audioSettings)
            input.expectsMediaDataInRealTime = true
            if writer.canAdd(input) {
                writer.add(input)
                audioInput = input
            }
        }

        guard writer.startWriting() else {
            throw writer.error ?? NSError(domain: "ScreenRecorder", code: 5, userInfo: [NSLocalizedDescriptionKey: "无法创建输出文件"])
        }

        self.writer = writer
        self.videoInput = videoInput
        self.audioInput = audioInput

        if recordMic {
            try setupMicrophoneSession()
        }

        let stream = SCStream(filter: filter, configuration: config, delegate: self)
        try stream.addStreamOutput(self, type: .screen, sampleHandlerQueue: writeQueue)
        if #available(macOS 13.0, *), recordSystemAudio {
            try stream.addStreamOutput(self, type: .audio, sampleHandlerQueue: writeQueue)
        }
        self.stream = stream

        try await stream.startCapture()
    }

    private func requestMicrophonePermission() async -> Bool {
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized:
            return true
        case .notDetermined:
            return await withCheckedContinuation { continuation in
                AVCaptureDevice.requestAccess(for: .audio) { granted in
                    continuation.resume(returning: granted)
                }
            }
        default:
            return false
        }
    }

    private func setupMicrophoneSession() throws {
        let device: AVCaptureDevice?
        if !args.micID.isEmpty {
            device = AVCaptureDevice(uniqueID: args.micID) ?? AVCaptureDevice.default(for: .audio)
        } else {
            device = AVCaptureDevice.default(for: .audio)
        }
        guard let mic = device else {
            throw NSError(domain: "ScreenRecorder", code: 6, userInfo: [NSLocalizedDescriptionKey: "未找到所选麦克风设备"])
        }
        let session = AVCaptureSession()
        let input = try AVCaptureDeviceInput(device: mic)
        guard session.canAddInput(input) else {
            throw NSError(domain: "ScreenRecorder", code: 7, userInfo: [NSLocalizedDescriptionKey: "无法打开麦克风输入"])
        }
        session.addInput(input)
        let output = AVCaptureAudioDataOutput()
        output.setSampleBufferDelegate(self, queue: writeQueue)
        guard session.canAddOutput(output) else {
            throw NSError(domain: "ScreenRecorder", code: 8, userInfo: [NSLocalizedDescriptionKey: "无法配置麦克风采集"])
        }
        session.addOutput(output)
        self.micSession = session
    }

    func requestStop(error: String? = nil) {
        writeQueue.async {
            guard !self.stopping else { return }
            self.stopping = true
            self.stopRequests.continuation.yield(error)
            self.stopRequests.continuation.finish()
        }
    }

    private func stop(error: String?) async {
        micSession?.stopRunning()
        micSession = nil

        if let stream = self.stream {
            try? await stream.stopCapture()
            self.stream = nil
        }

        // The stop request ran after all accepted samples on writeQueue.
        guard let writer else { return }
        if sessionStarted {
            videoInput?.markAsFinished()
            audioInput?.markAsFinished()
            await writer.finishWriting()
        } else {
            writer.cancelWriting()
            try? FileManager.default.removeItem(atPath: args.outputPath)
        }
        if let error {
            emitEvent("error", message: error)
        } else if !sessionStarted {
            emitEvent("error", message: "未捕获到有效视频画面")
        } else if writer.status == .completed {
            emitEvent("stopped", path: args.outputPath)
        } else {
            emitEvent("error", message: writer.error?.localizedDescription ?? "保存录屏文件失败")
        }
    }

    // MARK: - SCStreamOutput
    func stream(_ stream: SCStream, didOutputSampleBuffer sampleBuffer: CMSampleBuffer, of type: SCStreamOutputType) {
        guard CMSampleBufferDataIsReady(sampleBuffer), !stopping else { return }
        switch type {
        case .screen:
            guard let attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]],
                  let statusRaw = attachments.first?[.status] as? Int,
                  let status = SCFrameStatus(rawValue: statusRaw),
                  status == .complete else {
                return
            }
            let pts = CMSampleBufferGetPresentationTimeStamp(sampleBuffer)
            guard pts.isValid else { return }
            if !sessionStarted {
                writer?.startSession(atSourceTime: pts)
                sessionStarted = true
                firstVideoPTS = pts
            }
            if let videoInput = self.videoInput, videoInput.isReadyForMoreMediaData {
                videoInput.append(sampleBuffer)
            }
        case .audio:
            appendAudioSample(sampleBuffer)
        default:
            break
        }
    }

    // MARK: - AVCaptureAudioDataOutputSampleBufferDelegate
    func captureOutput(_ output: AVCaptureOutput, didOutput sampleBuffer: CMSampleBuffer, from connection: AVCaptureConnection) {
        guard CMSampleBufferDataIsReady(sampleBuffer) else { return }
        appendAudioSample(sampleBuffer)
    }

    private func appendAudioSample(_ sampleBuffer: CMSampleBuffer) {
        guard !stopping, sessionStarted, let audioInput = self.audioInput else { return }
        let pts = CMSampleBufferGetPresentationTimeStamp(sampleBuffer)
        guard pts.isValid, CMTimeCompare(pts, firstVideoPTS) >= 0 else { return }
        if audioInput.isReadyForMoreMediaData {
            audioInput.append(sampleBuffer)
        }
    }

    // MARK: - SCStreamDelegate
    func stream(_ stream: SCStream, didStopWithError error: Error) {
        requestStop(error: error.localizedDescription)
    }
}

// Entrypoint
signal(SIGPIPE, SIG_IGN)
let cliArgs = Array(CommandLine.arguments.dropFirst())
guard let subcommand = cliArgs.first else {
    emitEvent("error", message: "missing subcommand")
    exit(2)
}

switch subcommand {
case "list-audio":
    listAudioSources()
    exit(0)

case "thumbnail":
    var input = ""
    var maxWidth = 440
    var args = cliArgs.dropFirst().makeIterator()
    while let flag = args.next() {
        switch flag {
        case "--input":
            input = args.next() ?? ""
        case "--max-width":
            maxWidth = Int(args.next() ?? "") ?? 0
        default:
            fputs("unknown thumbnail option: \(flag)\n", stderr)
            exit(2)
        }
    }
    guard !input.isEmpty, maxWidth > 0 else {
        fputs("usage: screen-recorder thumbnail --input <path> [--max-width <px>]\n", stderr)
        exit(2)
    }

    Task {
        let asset = AVURLAsset(url: URL(fileURLWithPath: input))
        let generator = AVAssetImageGenerator(asset: asset)
        generator.appliesPreferredTrackTransform = true
        generator.maximumSize = CGSize(width: maxWidth, height: 0)
        generator.requestedTimeToleranceBefore = .zero
        generator.requestedTimeToleranceAfter = .zero
        do {
            let frame: CGImage
            if #available(macOS 13.0, *) {
                frame = try await generator.image(at: .zero).image
            } else {
                frame = try generator.copyCGImage(at: .zero, actualTime: nil)
            }
            guard let png = NSBitmapImageRep(cgImage: frame).representation(using: .png, properties: [:]) else {
                fputs("failed to encode video thumbnail\n", stderr)
                exit(1)
            }
            exit(writeOutput(png) ? 0 : 1)
        } catch {
            fputs("\(error.localizedDescription)\n", stderr)
            exit(1)
        }
    }
    dispatchMain()

case "record":
    guard let parsed = parseRecordArgs(Array(cliArgs.dropFirst())) else {
        emitEvent("error", message: "invalid record arguments")
        exit(2)
    }
    let recorder = ScreenRecorder(args: parsed)

    signal(SIGINT, SIG_IGN)
    signal(SIGTERM, SIG_IGN)
    let sigInt = DispatchSource.makeSignalSource(signal: SIGINT, queue: .global())
    sigInt.setEventHandler {
        recorder.requestStop()
    }
    sigInt.resume()
    let sigTerm = DispatchSource.makeSignalSource(signal: SIGTERM, queue: .global())
    sigTerm.setEventHandler {
        recorder.requestStop()
    }
    sigTerm.resume()

    DispatchQueue.global(qos: .utility).async {
        while let line = readLine() {
            if line.trimmingCharacters(in: .whitespacesAndNewlines) == "stop" {
                break
            }
        }
        recorder.requestStop()
    }

    Task {
        do {
            try await recorder.run()
            exit(0)
        } catch {
            emitEvent("error", message: error.localizedDescription)
            exit(1)
        }
    }

    dispatchMain()

default:
    emitEvent("error", message: "unknown subcommand")
    exit(2)
}
