package screenrec

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func TestRecordingStopAndDoneBothReceiveSavedPath(t *testing.T) {
	dir := t.TempDir()
	resources, _ := mygo.App.Path(mygo.PathResources)
	mygo.App.SetPath(mygo.PathResources, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathResources, resources) })

	// Simulate the helper's save protocol without capturing the screen.
	helper := `#!/bin/sh
printf '%s\n' '{"event":"started"}'
read -r command
[ "$command" = stop ] || exit 1
printf '%s\n' '{"event":"stopped"}'
`
	if err := os.WriteFile(filepath.Join(dir, "screen-recorder"), []byte(helper), 0755); err != nil {
		t.Fatal(err)
	}
	session, err := Start(context.Background(), Options{OutputDir: dir})
	if err != nil {
		t.Fatal(err)
	}

	path, err := session.Stop()
	if err != nil || path != session.OutputPath() {
		t.Fatalf("Stop returned %q, %v; want %q", path, err, session.OutputPath())
	}
	if res, ok := <-session.Done(); !ok || res.Err != nil || res.Path != path {
		t.Fatalf("Done returned %+v, %v; want saved path %q", res, ok, path)
	}
}
