// lirik-listen plays one track in the Spotify app on this Mac and records
// what that app plays, and nothing else, through a Core Audio process tap
// (macOS 14.2+), muted while it records so the room hears nothing. lirik
// turns the recording into timed lyrics with Whisper; the audio is the
// caller's to delete once it has.
//
//   lirik-listen --track spotify:track:ID --out FILE.wav [--max SECONDS]
//
// It reports on stdout, one JSON object a line:
//   {"event":"playing","duration":190.2}
//   {"event":"progress","position":12.3,"duration":190.2}
//   {"event":"done","offset":0.512,"duration":190.2,"sampleRate":48000}
//   {"event":"error","message":"..."}
// offset is where in the file the track's 0:00 is, in seconds, measured
// against the player's own position while recording.
//
// macOS asks once for leave to record the system's audio and to control
// Spotify, for the app that started it (the terminal, or lirik's).

import AppKit
import AVFoundation
import AudioToolbox
import CoreAudio
import Foundation

func emit(_ o: [String: Any]) {
    if let d = try? JSONSerialization.data(withJSONObject: o), let s = String(data: d, encoding: .utf8) {
        print(s)
        fflush(stdout)
    }
}

func fail(_ msg: String) -> Never {
    emit(["event": "error", "message": msg])
    exit(1)
}

// MARK: Spotify, by AppleScript

func script(_ src: String) -> NSAppleEventDescriptor? {
    var err: NSDictionary?
    let out = NSAppleScript(source: src)?.executeAndReturnError(&err)
    if let err, (err[NSAppleScript.errorNumber] as? Int) == -1743 {
        fail("macOS did not allow controlling Spotify: allow it in System Settings → Privacy & Security → Automation")
    }
    return err == nil ? out : nil
}

func spotify(_ cmd: String) -> NSAppleEventDescriptor? { script("tell application \"Spotify\" to \(cmd)") }

struct PlayerState {
    var playing: Bool
    var position: Double
    var track: String
    var duration: Double
}

func state() -> PlayerState? {
    guard let d = spotify("return {player state as string, player position, id of current track, duration of current track}"),
          d.numberOfItems == 4,
          let st = d.atIndex(1)?.stringValue,
          let pos = d.atIndex(2)?.doubleValue,
          let id = d.atIndex(3)?.stringValue,
          let dur = d.atIndex(4)?.doubleValue
    else { return nil }
    return PlayerState(playing: st == "playing", position: pos, track: id, duration: dur / 1000)
}

// MARK: Core Audio

func prop<T>(_ obj: AudioObjectID, _ sel: AudioObjectPropertySelector, _ initial: T) -> T? {
    var addr = AudioObjectPropertyAddress(mSelector: sel, mScope: kAudioObjectPropertyScopeGlobal, mElement: kAudioObjectPropertyElementMain)
    var value = initial
    var size = UInt32(MemoryLayout<T>.size)
    let st = withUnsafeMutableBytes(of: &value) { AudioObjectGetPropertyData(obj, &addr, 0, nil, &size, $0.baseAddress!) }
    return st == noErr ? value : nil
}

func list(_ obj: AudioObjectID, _ sel: AudioObjectPropertySelector) -> [AudioObjectID] {
    var addr = AudioObjectPropertyAddress(mSelector: sel, mScope: kAudioObjectPropertyScopeGlobal, mElement: kAudioObjectPropertyElementMain)
    var size: UInt32 = 0
    guard AudioObjectGetPropertyDataSize(obj, &addr, 0, nil, &size) == noErr, size > 0 else { return [] }
    var ids = [AudioObjectID](repeating: 0, count: Int(size) / MemoryLayout<AudioObjectID>.size)
    guard AudioObjectGetPropertyData(obj, &addr, 0, nil, &size, &ids) == noErr else { return [] }
    return ids
}

func string(_ obj: AudioObjectID, _ sel: AudioObjectPropertySelector) -> String? {
    var addr = AudioObjectPropertyAddress(mSelector: sel, mScope: kAudioObjectPropertyScopeGlobal, mElement: kAudioObjectPropertyElementMain)
    var size = UInt32(MemoryLayout<CFString?>.size)
    var value: Unmanaged<CFString>?
    guard AudioObjectGetPropertyData(obj, &addr, 0, nil, &size, &value) == noErr, let v = value else { return nil }
    return v.takeRetainedValue() as String
}

// spotifyProcesses are the audio process objects of the Spotify app and its
// helpers; one of them plays the sound.
func spotifyProcesses() -> [AudioObjectID] {
    list(AudioObjectID(kAudioObjectSystemObject), kAudioHardwarePropertyProcessObjectList).filter {
        (string($0, kAudioProcessPropertyBundleID) ?? "").hasPrefix("com.spotify.client")
    }
}

// MARK: Arguments

var trackURI = ""
var outPath = ""
var maxSeconds = 900.0
var args = CommandLine.arguments.dropFirst().makeIterator()
while let a = args.next() {
    switch a {
    case "--track": trackURI = args.next() ?? ""
    case "--out": outPath = args.next() ?? ""
    case "--max": maxSeconds = Double(args.next() ?? "") ?? maxSeconds
    default: fail("unknown argument \(a)")
    }
}
guard trackURI.hasPrefix("spotify:track:"), !outPath.isEmpty else {
    fail("usage: lirik-listen --track spotify:track:ID --out FILE.wav [--max SECONDS]")
}

// MARK: The app, and its audio

if NSWorkspace.shared.runningApplications.first(where: { $0.bundleIdentifier == "com.spotify.client" }) == nil {
    guard let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: "com.spotify.client") else { fail("the Spotify app is not installed") }
    let cfg = NSWorkspace.OpenConfiguration()
    cfg.activates = false
    let sem = DispatchSemaphore(value: 0)
    NSWorkspace.shared.openApplication(at: url, configuration: cfg) { _, _ in sem.signal() }
    sem.wait()
    Thread.sleep(forTimeInterval: 4)
}

// startTrack plays the track and waits until the app does, then pauses it.
func startTrack() -> PlayerState? {
    _ = spotify("play track \"\(trackURI)\"")
    let t0 = Date()
    while Date().timeIntervalSince(t0) < 15 {
        if let s = state(), s.track == trackURI, s.playing { break }
        Thread.sleep(forTimeInterval: 0.1)
    }
    _ = spotify("pause")
    guard let s = state(), s.track == trackURI else { return nil }
    return s
}

// The app is among the system's audio processes once it has played
// anything; a fresh one is made to play first, which is heard for a moment.
var procs = spotifyProcesses()
var first: PlayerState?
if procs.isEmpty {
    first = startTrack()
    procs = spotifyProcesses()
}
guard !procs.isEmpty else { fail("Spotify's audio was not found among the system's audio processes") }

// MARK: Tap it, muted

let desc = CATapDescription(stereoMixdownOfProcesses: procs)
desc.uuid = UUID()
desc.isPrivate = true
desc.muteBehavior = .muted
var tapID = AudioObjectID(kAudioObjectUnknown)
guard AudioHardwareCreateProcessTap(desc, &tapID) == noErr else {
    fail("macOS refused the audio tap: allow the app that runs lirik to record system audio in System Settings → Privacy & Security → Screen & System Audio Recording")
}

guard var asbd = prop(tapID, kAudioTapPropertyFormat, AudioStreamBasicDescription()) else {
    AudioHardwareDestroyProcessTap(tapID)
    fail("could not read the tap's format")
}
guard let format = AVAudioFormat(streamDescription: &asbd) else {
    AudioHardwareDestroyProcessTap(tapID)
    fail("unsupported tap format")
}

guard let outputID = prop(AudioObjectID(kAudioObjectSystemObject), kAudioHardwarePropertyDefaultSystemOutputDevice, AudioObjectID(0)),
      let outputUID = string(outputID, kAudioDevicePropertyDeviceUID)
else {
    AudioHardwareDestroyProcessTap(tapID)
    fail("no audio output device")
}

let aggDesc: [String: Any] = [
    kAudioAggregateDeviceNameKey: "lirik-listen",
    kAudioAggregateDeviceUIDKey: UUID().uuidString,
    kAudioAggregateDeviceMainSubDeviceKey: outputUID,
    kAudioAggregateDeviceIsPrivateKey: true,
    kAudioAggregateDeviceIsStackedKey: false,
    kAudioAggregateDeviceTapAutoStartKey: true,
    kAudioAggregateDeviceSubDeviceListKey: [[kAudioSubDeviceUIDKey: outputUID]],
    kAudioAggregateDeviceTapListKey: [[kAudioSubTapDriftCompensationKey: true, kAudioSubTapUIDKey: desc.uuid.uuidString]],
]
var aggID = AudioObjectID(kAudioObjectUnknown)
guard AudioHardwareCreateAggregateDevice(aggDesc as CFDictionary, &aggID) == noErr else {
    AudioHardwareDestroyProcessTap(tapID)
    fail("could not create the recording device")
}

func cleanup() {
    AudioHardwareDestroyAggregateDevice(aggID)
    AudioHardwareDestroyProcessTap(tapID)
}

let file: AVAudioFile
do {
    file = try AVAudioFile(forWriting: URL(fileURLWithPath: outPath), settings: format.settings, commonFormat: .pcmFormatFloat32, interleaved: format.isInterleaved)
} catch {
    cleanup()
    fail("could not write \(outPath): \(error.localizedDescription)")
}

// What comes through before the track is back at its start is dropped;
// frames counts what was written since, read against the player's
// position to tell where the track's start is in the file.
let lock = NSLock()
var recording = false
var frames: Int64 = 0
var writeError: String?
let queue = DispatchQueue(label: "lirik-listen.io")
var procID: AudioDeviceIOProcID?
let ioStatus = AudioDeviceCreateIOProcIDWithBlock(&procID, aggID, queue) { _, input, _, _, _ in
    lock.lock()
    let on = recording
    lock.unlock()
    guard on, let buf = AVAudioPCMBuffer(pcmFormat: format, bufferListNoCopy: input, deallocator: nil) else { return }
    do {
        try file.write(from: buf)
        lock.lock()
        frames += Int64(buf.frameLength)
        lock.unlock()
    } catch {
        lock.lock()
        writeError = error.localizedDescription
        lock.unlock()
    }
}
guard ioStatus == noErr, let procID else {
    cleanup()
    fail("could not start recording")
}
guard AudioDeviceStart(aggID, procID) == noErr else {
    AudioDeviceDestroyIOProcID(aggID, procID)
    cleanup()
    fail("could not start recording")
}

func stopRecording() {
    AudioDeviceStop(aggID, procID)
    AudioDeviceDestroyIOProcID(aggID, procID)
    cleanup()
    // The WAV header gets its sizes only when the file is closed.
    queue.sync { file.close() }
}

func quit(_ msg: String) -> Never {
    _ = spotify("pause")
    stopRecording()
    fail(msg)
}

// Stopped (SIGTERM, Ctrl-C) it pauses the app before the tap goes, or the
// song would go on aloud.
signal(SIGINT, SIG_IGN)
signal(SIGTERM, SIG_IGN)
var stopped = false
var sources: [DispatchSourceSignal] = []
for sig in [SIGINT, SIGTERM] {
    let src = DispatchSource.makeSignalSource(signal: sig, queue: .main)
    src.setEventHandler { stopped = true }
    src.resume()
    sources.append(src)
}

// MARK: Play it through

if first == nil { first = startTrack() }
guard let first else { quit("Spotify did not start the track (is the app signed in, and the track available?)") }
_ = spotify("set player position to 0")
Thread.sleep(forTimeInterval: 0.3)
lock.lock()
recording = true
lock.unlock()
Thread.sleep(forTimeInterval: 0.2)
_ = spotify("play")

func written() -> Int64 {
    lock.lock()
    defer { lock.unlock() }
    if let writeError { quit("writing the recording: \(writeError)") }
    return frames
}

let rate = format.sampleRate
var offsets: [Double] = []
var duration = first.duration
var lastReport = Date.distantPast
var moving = Date()
let recStart = Date()

emit(["event": "playing", "duration": duration])
while !stopped {
    RunLoop.main.run(until: Date().addingTimeInterval(0.25))
    let before = written()
    guard let s = state() else { continue }
    let after = written()
    if s.track != trackURI { break } // it moved on: the track is through
    duration = s.duration
    if s.playing {
        moving = Date()
        // The player's position against what was recorded by then: the
        // median of these is where its 0:00 is in the file.
        if s.position > 0.5 { offsets.append(Double(before + after) / 2 / rate - s.position) }
    } else if Date().timeIntervalSince(moving) > 4 {
        if s.position >= duration - 1.5 { break }
        quit("playback stopped at \(Int(s.position)) s")
    }
    if s.position >= duration - 0.3 {
        Thread.sleep(forTimeInterval: 0.5)
        break
    }
    if Date().timeIntervalSince(recStart) > maxSeconds { break }
    if Date().timeIntervalSince(lastReport) >= 1 {
        emit(["event": "progress", "position": s.position, "duration": duration])
        lastReport = Date()
    }
}
if stopped { quit("stopped") }
_ = spotify("pause")
stopRecording()
guard offsets.count >= 3 else { fail("could not follow the player's position") }
offsets.sort()
emit(["event": "done", "offset": offsets[offsets.count / 2], "duration": duration, "sampleRate": rate])
