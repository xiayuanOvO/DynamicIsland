package screenrec

import "testing"

func TestResolveLegacyWindowsMicrophone(t *testing.T) {
	const name = "USB 麦克风"
	mic := AudioSource{ID: "mic:device1", Name: name, Kind: AudioMic, DeviceID: "device1"}
	sources := append(DefaultAudioSources(), mic)
	if got := ResolveAudioSource(sources, "mic:"+name); got != mic {
		t.Fatalf("legacy ID resolved to %+v, want %+v", got, mic)
	}
	sources = append(sources, AudioSource{ID: "mic:device2", Name: name, Kind: AudioMic, DeviceID: "device2"})
	if got := ResolveAudioSource(sources, "mic:"+name); got.Kind != AudioNone {
		t.Fatalf("ambiguous legacy ID resolved to %+v", got)
	}
}
