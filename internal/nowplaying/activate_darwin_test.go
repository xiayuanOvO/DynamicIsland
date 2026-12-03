//go:build darwin

package nowplaying

import (
	"context"
	"testing"
)

func TestActivateSourceDarwin(t *testing.T) {
	orig := openDarwinBundle
	t.Cleanup(func() { openDarwinBundle = orig })

	var got []string
	openDarwinBundle = func(_ context.Context, bundleID string) error {
		got = append(got, bundleID)
		return nil
	}

	if err := ActivateSource(context.Background(), "applescript:com.apple.Music"); err != nil {
		t.Fatalf("ActivateSource(applescript): %v", err)
	}
	if err := ActivateSource(context.Background(), "com.google.Chrome.app.douyin"); err != nil {
		t.Fatalf("ActivateSource(bundle): %v", err)
	}
	if len(got) != 2 || got[0] != "com.apple.Music" || got[1] != "com.google.Chrome.app.douyin" {
		t.Fatalf("activated bundles = %v", got)
	}

	for _, bad := range []string{"", "   ", "-a", "com.bad id"} {
		if err := ActivateSource(context.Background(), bad); err == nil {
			t.Errorf("ActivateSource(%q) should fail", bad)
		}
	}
}
