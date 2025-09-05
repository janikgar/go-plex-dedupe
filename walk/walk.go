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

	"slices"

	"github.com/dhowden/tag"
	"github.com/janikgar/go-plex-dedupe/db"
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

func (w *Walker) walk(ctx context.Context, wg *sync.WaitGroup, existingPaths []string, paths chan<- string, errs chan<- error) {
	err := filepath.WalkDir(w.baseDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if slices.Contains(existingPaths, path) {
			w.logger.InfoContext(ctx, "path in DB; skipping", slog.String("path", path))
			return nil
		}

		match, err := regexp.MatchString(`\.(mp3|m4a|ogg)$`, path)
		if err != nil {
			return err
		}

		if match {
			paths <- path
		}
		return nil
	})
	errs <- err
	wg.Done()
}

func (w *Walker) tag(ctx context.Context, paths <-chan string, errs <-chan error) {
	for {
		select {
		case <-ctx.Done():
			w.logger.DebugContext(ctx, "cancelling")
		case path := <-paths:
			tagMeta, checksum, err := getTags(path)
			if err != nil {
				w.logger.ErrorContext(ctx, "could not get tags", slog.String("path", path))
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
				Location:    path,
				Checksum:    checksum,
				Title:       title,
				Artist:      artist,
				AlbumArtist: albumArtist,
				Track:       uint(trackNum),
			}
			err = w.db.Create(track)
			if err != nil {
				w.logger.ErrorContext(ctx, "error adding record", slog.String("path", path), slog.String("error", err.Error()))
			} else {
				w.logger.InfoContext(ctx, "added", slog.String("path", path))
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
	paths := make(chan string, 4)
	errs := make(chan error)

	w.logger.InfoContext(ctx, "starting walk")

	var wg sync.WaitGroup
	wg.Add(1)

	existingPaths, err := w.db.GetPaths()
	if err != nil {
		w.logger.WarnContext(ctx, "could not get existing paths", slog.String("error", err.Error()))
		return err
	}

	go w.walk(ctx, &wg, existingPaths, paths, errs)
	go w.tag(ctx, paths, errs)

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
