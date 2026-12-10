package nowplaying

import (
	"context"
	"errors"
	"testing"
	"unsafe"
)

func TestActivateSourceCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, src := range []string{"TestPackage!App", "missing-player.exe"} {
		if err := ActivateSource(ctx, src); !errors.Is(err, context.Canceled) {
			t.Errorf("ActivateSource(%q) = %v", src, err)
		}
	}
}

func TestWindowSearchReusesCallbackWithIndependentState(t *testing.T) {
	got := findTopLevelWindowByExe("outer.exe", func(cb uintptr, param unsafe.Pointer) error {
		outer := (*windowSearch)(param)
		outer.found = 11
		inner := findTopLevelWindowByExe("inner.exe", func(other uintptr, data unsafe.Pointer) error {
			search := (*windowSearch)(data)
			if cb == 0 || cb != other || search == outer || search.targetExe != "inner.exe" || search.found != 0 {
				t.Fatal("nested search must reuse only the callback")
			}
			search.found = 22
			return nil
		})
		if inner != 22 || outer.targetExe != "outer.exe" {
			t.Fatal("search state was mixed")
		}
		return nil
	})
	if got != 11 {
		t.Fatalf("outer search returned %d", got)
	}
}
