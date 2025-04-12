package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/janikgar/go-plex-dedupe/db"
	"github.com/janikgar/go-plex-dedupe/walk"
)

func main() {
	args := os.Args
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	ctx, cancelFunc := context.WithTimeout(context.TODO(), time.Second*3)
	defer cancelFunc()

	database, err := db.Open("music.db", logger)
	if err != nil {
		logger.Error("could not open db", slog.Any("error", err))
		os.Exit(1)
	}

	err = database.Migrate()
	if err != nil {
		os.Exit(1)
	}

	if len(args) > 1 {
		walker := walk.NewWalker(args[1], logger, database)
		err := walker.FindMP3(ctx, true)

		if err != nil {
			logger.Error(fmt.Sprintf("error finding mp3 files: %s", err.Error()))
			os.Exit(1)
		}
	}
}
