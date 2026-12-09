package island

import (
	"bytes"
	"crypto/sha256"
	"image"
	"os"
	"slices"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

type playerArtwork struct {
	hash  [32]byte
	cover *ui.Bitmap
	tones [3]ui.Color
}

// The compact island keeps its small bitmap. Decode the original only while
// the player is open, and keep using the thumbnail until it is ready.
func (p *fullscreenPlayer) updateArtwork(m *islandMedia) {
	hash := m.artworkHash
	if p.art.hash == hash {
		return
	}
	p.art = playerArtwork{hash: hash}
	if m.artworkCacheDir == "" || m.artwork == nil || p.win == nil {
		return
	}
	path := artworkCachePath(m.artworkCacheDir, m.track.ArtworkKey())
	go func() {
		defer measurePerformance().finish("后台/全屏封面")
		data, err := os.ReadFile(path)
		if err != nil || sha256.Sum256(data) != hash {
			return
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		art := preparePlayerArtwork(img)
		art.hash = hash
		p.win.Update(func() {
			if p.art.hash == hash {
				p.art = art
			}
		})
	}()
}

func preparePlayerArtwork(img image.Image) playerArtwork {
	b := img.Bounds()
	// Sample the image by luminance so highlights and shadows retain their
	// own hues even when the dominant color is nearly neutral.
	samples := make([]ui.Color, 0, 32*32)
	for y := range 32 {
		for x := range 32 {
			r, g, bv, a := img.At(b.Min.X+(2*x+1)*b.Dx()/64, b.Min.Y+(2*y+1)*b.Dy()/64).RGBA()
			if a >= 0x8000 {
				samples = append(samples, ui.RGB(uint8(r*255/a), uint8(g*255/a), uint8(bv*255/a)))
			}
		}
	}
	light := func(c ui.Color) int { return 3*int(c.R) + 6*int(c.G) + int(c.B) }
	slices.SortFunc(samples, func(a, b ui.Color) int { return light(a) - light(b) })
	var art playerArtwork
	if len(samples) > 0 {
		for i, mid := range []int{14, 50, 86} {
			band := samples[len(samples)*(mid-9)/100 : (len(samples)*(mid+9)+99)/100]
			var red, green, blue int
			for _, s := range band {
				red += int(s.R)
				green += int(s.G)
				blue += int(s.B)
			}
			art.tones[i] = ui.RGB(uint8(red/len(band)), uint8(green/len(band)), uint8(blue/len(band)))
		}
	}
	const limit = 1080
	if side := max(b.Dx(), b.Dy()); side > limit {
		dst := image.NewRGBA(image.Rect(0, 0, max(1, b.Dx()*limit/side), max(1, b.Dy()*limit/side)))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img = dst
	}
	art.cover = ui.NewBitmap(img)
	return art
}

func (p *fullscreenPlayer) mistTones(base ui.Color) [3]ui.Color {
	if p.art.tones[0].A != 0 {
		return p.art.tones
	}
	return [3]ui.Color{base, base, base}
}

func (p *fullscreenPlayer) cover(c *ui.Context, m *islandMedia, size float32) ui.Element {
	radius := clamp32(size*0.03, 6, 16)
	box := ui.Box(c).Size(size, size).Shrink(0).Radius(radius).Clip().Label("专辑封面")
	if size > 120 {
		box.Shadow(0, size*0.045, size*0.10, -size*0.025, ui.RGBA(0, 0, 0, 0.30))
	}
	if p.art.cover == nil {
		return m.populateCover(c, box, size)
	}
	return box.Children(func() { ui.Image(c, p.art.cover).Fill().Fit(ui.Cover) })
}
