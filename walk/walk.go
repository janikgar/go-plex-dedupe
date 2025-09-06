package walk

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/dhowden/tag"
	"github.com/janikgar/go-plex-dedupe/db"
	"github.com/janikgar/go-plex-dedupe/types"
)

type Walker struct {
	baseDir string
	logger  *slog.Logger
	db      *db.DB
}

func NewWalker(basedir string, logger *slog.Logger, database *db.DB) (w *Walker) {
	w = &Walker{
		baseDir: basedir,
		logger:  logger,
		db:      database,
	}

	w.logger.Info("basedir", slog.String("dir", basedir))

	return w
}

func (w *Walker) walk(ctx context.Context, wg *sync.WaitGroup, existingPaths []types.WalkPath, wPaths chan<- types.WalkPath, errs chan<- error) {
	existingPathMap := make(map[string]time.Time, len(existingPaths))

	for _, ep := range existingPaths {
		existingPathMap[ep.Path] = ep.ModTime
	}

	err := filepath.WalkDir(w.baseDir, func(pathName string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		mTime := info.ModTime()

		if modTime, ok := existingPathMap[pathName]; ok {
			if modTime.After(mTime) {
				w.logger.DebugContext(ctx, "path in DB and not changed; skipping", slog.String("path", pathName))
				return nil
			}
		}

		match, err := regexp.MatchString(`\.(mp3|m4a|ogg)$`, pathName)
		if err != nil {
			return err
		}

		if match {
			wPaths <- types.WalkPath{Path: pathName, ModTime: mTime}
		}
		return nil
	})
	errs <- err
	wg.Done()
}

func (w *Walker) tag(ctx context.Context, wPaths <-chan types.WalkPath, errs <-chan error) {
	for {
		select {
		case <-ctx.Done():
			w.logger.DebugContext(ctx, "cancelling")
		case wPath := <-wPaths:
			tagMeta, checksum, err := getTags(wPath.Path)
			if err != nil {
				w.logger.ErrorContext(ctx, "could not get tags", slog.String("path", wPath.Path))
				continue
			}

			var trackNum int
			var title, artist, albumArtist string

			if tagMeta != nil {
				trackNum, _ = tagMeta.Track()
				title = tagMeta.Title()
				artist = tagMeta.Artist()
				albumArtist = tagMeta.AlbumArtist()
			}

			track := &db.Track{
				Location:    wPath.Path,
				Checksum:    checksum,
				Title:       title,
				Artist:      artist,
				AlbumArtist: albumArtist,
				Track:       uint(trackNum),
			}
			// err = w.db.Create(track)
			err = w.db.Upsert(track)
			if err != nil {
				w.logger.ErrorContext(ctx, "error adding record", slog.String("path", wPath.Path), slog.String("error", err.Error()))
			} else {
				w.logger.InfoContext(ctx, "added", slog.String("path", wPath.Path))
			}
		case err := <-errs:
			if err != nil {
				w.logger.ErrorContext(ctx, "error walking directory", slog.String("error", err.Error()))
			}
		}
	}
}

// FindMP3
func (w *Walker) FindMP3(ctx context.Context, recurse bool) (err error) {
	wPaths := make(chan types.WalkPath, 4)
	errs := make(chan error)

	w.logger.InfoContext(ctx, "starting walk")

	var wg sync.WaitGroup
	wg.Add(1)

	existingPaths, err := w.db.GetPaths()
	if err != nil {
		w.logger.WarnContext(ctx, "could not get existing paths", slog.String("error", err.Error()))
		return err
	}

	go w.walk(ctx, &wg, existingPaths, wPaths, errs)
	go w.tag(ctx, wPaths, errs)

	wg.Wait()

	w.logger.InfoContext(ctx, "done")

	return nil
}

func getTags(path string) (tagMeta tag.Metadata, checksum string, err error) {
	var file *os.File
	file, err = os.OpenFile(path, os.O_RDONLY, 0x400)
	if err != nil {
		return
	}

	checksum, err = tag.Sum(file)
	if err != nil {
		err = fmt.Errorf("could not make checksum for %s: %w", path, err)
		return
	}

	_, err = file.Seek(0, 0)
	if err != nil {
		err = fmt.Errorf("could not rewind file %s: %w", path, err)
		return
	}

	tagMeta, err = tag.ReadFrom(file)
	if err != nil {
		err = fmt.Errorf("could not read tags for %s: %w", path, err)
	}

	return
}
