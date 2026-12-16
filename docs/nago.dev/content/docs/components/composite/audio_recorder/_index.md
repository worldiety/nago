---
title: Audio Recorder
---

The audio recorder is a button with a microphone. A click asks the browser for the microphone and starts the
recording. It then shows the elapsed time and the level, together with *Discard* and *Done*. A finished recording is
uploaded and handed to the application as a file.

```go
func view(wnd core.Window) core.View {
    recording := core.AutoState[bool](wnd)
    recordings := core.AutoState[[]string](wnd)

    return VStack(
        AudioRecorder(recording, func(f core.File) {
            size, _ := f.Size()
            recordings.Set(append(recordings.Get(), fmt.Sprintf("%s: %d KB", f.Name(), size/1024)))
        }).
            MaxDuration(time.Minute).
            AccessibilityLabel("Record a note").
            Frame(Frame{}.FullWidth()),
        Text("Received: "+strings.Join(recordings.Get(), ", ")),
    ).Gap(L16)
}
```

The recording is a WAV file with 16 kHz, 16 bit and a single channel, which every speech recognition reads. A minute
takes a bit less than 2 MB. It is held in memory, so store it yourself if you need it later. Nothing leaves the browser
until the user finishes, and a discarded recording is never uploaded.

## The state

The state tells whether the recorder is active: from the click until the recording has arrived or has been discarded,
also while the browser asks for the permission or while the recorder shows why it failed. Use it to give the recorder
the place of other controls meanwhile, because it needs more room than its button. The recording goes on if the
recorder moves to another place of the view, as long as it keeps its state. If it disappears, the recording is
discarded.

The buttons of the recorder take the place of each other, so it ignores clicks in the first half second of each step.
Otherwise a double click on *Done* would discard the recording. Keep this in mind for a button of your own, which takes
the place of the recorder, e.g. to cancel what you do with the recording.

The state only reports: setting it neither starts nor stops a recording. It also identifies the recorder, so each one
needs a state of its own.

## Limits

- A browser gives access to the microphone only for a page via HTTPS or from localhost.
- The user has to allow the microphone. If they refuse, or if there is no microphone, the recorder says so.
- A recording without any sound is not handed over, because the microphone is muted then. The recorder says so as well.
- A recording ends by itself at its maximum duration, 5 minutes by default, and is handed over like a finished one.
  The same happens if the microphone is unplugged.

## Constructors

```go
func AudioRecorder(recording *core.State[bool], onRecorded func(recording core.File)) TAudioRecorder
```

AudioRecorder creates a recorder. onRecorded is called on the event loop of the window with each finished recording.

## Methods

| Method | Description |
|--------|-------------|
| `AccessibilityLabel(label string) TAudioRecorder` | AccessibilityLabel names the button, which starts the recording, for screen readers and as its tooltip. |
| `Disabled(disabled bool) TAudioRecorder` | Disabled keeps the user from starting a recording. A running one can still be finished or discarded. |
| `Frame(frame Frame) TAudioRecorder` | Frame sets the layout frame of the recorder. |
| `MaxDuration(d time.Duration) TAudioRecorder` | MaxDuration limits the recording, which is finished by itself then. Zero or less applies `DefaultAudioDuration`. |

## Testing

`nagotest.Window.RecordAudio` records the given file:

```go
w.RecordAudio(w.Find(nagotest.Type[*proto.AudioRecorder]()), nagotest.File("recording.wav", wav))
```

## Related

- [Transcribe speech](/docs/systems/ai_management/#transcribe-speech) turns a recording into text
- [Dictate a message](/docs/systems/ai_management/#dictate-a-message) in the chat of the AI assistant
- Tutorial [tutorial-124-audio-recorder](/docs/examples/tutorial-124-audio-recorder/)
