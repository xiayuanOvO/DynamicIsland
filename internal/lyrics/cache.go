package lyrics

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	cacheCleanupMarker   = ".last-cleanup"
	cacheCleanupInterval = 24 * time.Hour
)

type Cache struct {
	dir string
}

func NewCache(dataDir string) Cache {
	return Cache{dir: filepath.Join(dataDir, "cache", "lyrics")}
}

func (c Cache) path(song Song) string {
	key := fmt.Sprintf("%q %q %q %g", song.Title, song.Artist, song.Album, song.Duration)
	return filepath.Join(c.dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(key))))
}

func (c Cache) Save(song Song, lines Lines) error {
	data, err := json.Marshal(lines)
	if err != nil {
		return err
	}
	return c.write(c.path(song), data)
}

// Different lyric editions of the same song can have different time bases.
type savedAlignment struct {
	Timeline [sha256.Size]byte
	Offset   float64
}

func (c Cache) LoadAlignment(song Song, lines Lines) float64 {
	if c.dir == "" || len(lines) == 0 {
		return 0
	}
	data, err := os.ReadFile(c.path(song) + ".sync.json")
	var saved savedAlignment
	if err != nil || json.Unmarshal(data, &saved) != nil || math.Abs(saved.Offset) > maxAlignment {
		return 0
	}
	raw, err := json.Marshal(lines)
	if err != nil || sha256.Sum256(raw) != saved.Timeline {
		return 0
	}
	return saved.Offset
}

func (c Cache) SaveAlignment(song Song, lines Lines, offset float64) error {
	raw, err := json.Marshal(lines)
	if err != nil {
		return err
	}
	data, err := json.Marshal(savedAlignment{Timeline: sha256.Sum256(raw), Offset: offset})
	if err != nil {
		return err
	}
	return c.write(c.path(song)+".sync.json", data)
}

func (c Cache) write(path string, data []byte) error {
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(c.dir, ".lyrics-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	if err := temp.Close(); writeErr != nil || err != nil {
		return errors.Join(writeErr, err)
	}
	return os.Rename(temp.Name(), path)
}

func (c Cache) Size() (int64, error) {
	entries, err := os.ReadDir(c.dir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var size int64
	for _, entry := range entries {
		if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return 0, err
		}
		size += info.Size()
	}
	return size, nil
}

// CleanupExpired removes cached lyric files downloaded more than one month ago.
// It skips scanning when the previous cleanup ran less than one day earlier.
func (c Cache) CleanupExpired(now time.Time) (int, error) {
	if c.dir == "" {
		return 0, nil
	}
	entries, err := os.ReadDir(c.dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	markerPath := filepath.Join(c.dir, cacheCleanupMarker)
	if data, err := os.ReadFile(markerPath); err == nil {
		if last, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(data))); err == nil {
			if !now.Before(last) && now.Sub(last) < cacheCleanupInterval {
				return 0, nil
			}
		}
	}

	cutoff := now.AddDate(0, -1, 0)
	removed := 0
	var firstErr error
	for _, entry := range entries {
		if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) && firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(c.dir, entry.Name())); err == nil {
			removed++
		} else if !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	if err := os.WriteFile(markerPath, []byte(now.UTC().Format(time.RFC3339Nano)), 0600); err != nil && firstErr == nil {
		firstErr = err
	}
	return removed, firstErr
}

func (c Cache) Delete(song Song) error {
	if c.dir == "" {
		return nil
	}
	for _, path := range []string{c.path(song), c.path(song) + ".sync.json"} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (c Cache) Clear() error {
	return os.RemoveAll(c.dir)
}
