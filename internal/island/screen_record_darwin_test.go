package island

import (
	"testing"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

func TestMacRecordRegionsMissingAXResults(t *testing.T) {
	app, timeout, at, attrs, release := axApplication, axTimeout, axElementAt, axAttributes, releaseCF
	defer func() {
		axApplication, axTimeout, axElementAt, axAttributes, releaseCF = app, timeout, at, attrs, release
	}()
	axApplication = func(int32) objc.ID { return 1 }
	axTimeout = func(objc.ID, float32) int32 { return 0 }
	axAttributes = func(objc.ID, objc.ID, uint32, *objc.ID) int32 { return 0 }
	for want, element := range []objc.ID{0, 2} {
		axElementAt = func(_ objc.ID, _, _ float32, out *objc.ID) int32 {
			*out = element
			return 0
		}
		released := 0
		releaseCF = func(id objc.ID) {
			if id == 0 {
				t.Fatal("released a null AX result")
			}
			released++
		}
		if regions := macRecordRegions(1, mygo.Rectangle{})(0, 0); len(regions) != 0 {
			t.Fatalf("unexpected regions: %v", regions)
		}
		if released != want+1 {
			t.Fatalf("element %d: released %d objects", element, released)
		}
	}
}
