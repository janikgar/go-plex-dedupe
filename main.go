package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"runtime/pprof"
	"slices"
	"time"

	"github.com/janikgar/go-plex-dedupe/db"
	"github.com/janikgar/go-plex-dedupe/walk"
)

func main() {
	help := flag.Bool("h", false, "help")
	dbLocation := flag.String("db", "music.db", "Path to the dedupe database")
	findDupes := flag.Bool("find", false, "find duplicates")
	dedupe := flag.Bool("dedupe", false, "remove duplicates (keep the longest path)")
	cpuprof := flag.Bool("cpuprof", false, "write CPU profile")
	memprof := flag.Bool("memprof", false, "write memory profile")

	flag.Parse()

	if *help {
		flag.PrintDefaults()
		os.Exit(0)
	}

	logger := slog.New(
		slog.NewTextHandler(
			os.Stdout,
			&slog.HandlerOptions{
				Level: slog.LevelInfo,
			},
		),
	)

	var profFile *os.File
	var err error

	if *cpuprof {
		profFile, err = os.Create("cpu.pprof")
		if err != nil {
			logger.Error("could not open pprof", slog.String("filename", "cpu.pprof"), slog.Any("error", err))
		}
		defer profFile.Close()

		err = pprof.StartCPUProfile(profFile)
		if err != nil {
			logger.Error("could not start profile", slog.Any("error", err))
		}
		defer pprof.StopCPUProfile()
	}

	ctx, cancelFunc := context.WithTimeout(context.TODO(), time.Second*3)
	defer cancelFunc()

	database, err := db.Open(*dbLocation, logger)
	if err != nil {
		logger.Error("could not open db", slog.Any("error", err))
		os.Exit(1)
	}

	if *findDupes {
		dupes, err := database.FindDupes()
		if err != nil {
			logger.Error("could not find dupes", slog.Any("error", err))
			return
		}

		for id, filenames := range dupes {
			newFileNames := slices.SortedStableFunc(slices.Values(filenames), func(a, b string) int {
				return -1 * cmp.Compare(len(a), len(b))
			})
			for i, newFileName := range newFileNames {
				verb := "KEEP"
				if i != 0 {
					verb = "DROP"
					if *dedupe {
						verb = "DELETED"
						if err = os.Remove(newFileName); err != nil {
							logger.Error("could not remove file %s", newFileName, slog.Any("err", err))
						}
						if err = database.DeleteByLocation(newFileName); err != nil {
							logger.Error("could not remove file %s from database", newFileName, slog.Any("err", err))
						}
					}
				}
				fmt.Printf("%s: %s %s\n", id, verb, newFileName)
			}
		}

		return
	} else if len(flag.Args()) > 0 {
		err = database.Migrate()
		if err != nil {
			os.Exit(1)
		}

		walker := walk.NewWalker(flag.Args()[0], logger, database)
		err := walker.FindMP3(ctx, true)

		if err != nil {
			logger.Error(fmt.Sprintf("error finding mp3 files: %s", err.Error()))
			os.Exit(1)
		}
	}

	if *memprof {
		memProfFile, err := os.Create("mem.pprof")
		if err != nil {
			logger.Error("could not open mem pprof", slog.String("filename", "mem.pprof"), slog.Any("error", err))
		}
		defer memProfFile.Close()

		runtime.GC()

		if err := pprof.Lookup("allocs").WriteTo(memProfFile, 0); err != nil {
			logger.Error("could not write mem pprof", slog.String("filename", "mem.pprof"), slog.Any("error", err))
		}
	}
}
