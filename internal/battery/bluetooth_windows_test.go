package battery

import (
	"slices"
	"testing"
)

func TestDecodeWindowsBluetooth(t *testing.T) {
	pnp := `[{"ID":"a","Name":"无线鼠标","Categories":["Input.Mouse"],"Percent":0},` +
		`{"ID":"b","Name":"耳机","Categories":["Audio.Headphone"],"Percent":null}]`
	withBLE := `[{"ID":"b","Name":"耳机","Categories":["Audio.Headphone"],"Percent":12},` +
		`{"ID":"a","Name":"无线鼠标","Categories":["Input.Mouse"],"Percent":0}]`
	mouse := Reading{ID: "bt:a", Name: "无线鼠标", Kind: Mouse, Percent: 0}
	headphones := Reading{ID: "bt:b", Name: "耳机", Kind: Headphones, Percent: UnknownPercent}
	withLevel := headphones
	withLevel.Percent = 12

	for _, tc := range []struct {
		name, output string
		want         []Reading
	}{
		{"unavailable", "", nil},
		{"PnP retained after interrupted BLE read", pnp + "\r\n[{", []Reading{mouse, headphones}},
		{"BLE updates the same device", pnp + "\r\n" + withBLE, []Reading{mouse, withLevel}},
		{"disconnected", pnp + "\r\n[]", []Reading{}},
		{"invalid percentage", `[{"ID":"c","Name":"键盘","Categories":["Input.Keyboard"],"Percent":255}]`,
			[]Reading{{ID: "bt:c", Name: "键盘", Kind: Keyboard, Percent: UnknownPercent}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := decodeWindowsBluetooth([]byte(tc.output))
			if (got == nil) != (tc.want == nil) || !slices.Equal(got, tc.want) {
				t.Fatalf("readings = %#v, want %#v", got, tc.want)
			}
		})
	}
}
