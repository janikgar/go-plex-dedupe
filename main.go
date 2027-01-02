package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"regexp"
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
	dryrun := flag.Bool("dryrun", true, "dryrun")
	method := flag.String("method", "shortest", "dedupe method (shortest, parenthesized)")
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

		if *dedupe {
			switch *method {
			case "shortest":
				keepShortest(dupes, *logger, *database, *dryrun)
			}
		}
		return
	} else if len(flag.Args()) > 0 {
		err = database.Migrate()
		if err != nil {
			logger.Error("error migrating database", slog.Any("error", err))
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

func keepShortest(dupes map[string][]string, logger slog.Logger, database db.DB, dryrun bool) {
	var err error
	for id, filenames := range dupes {
		newFileNames := slices.SortedStableFunc(slices.Values(filenames), func(a, b string) int {
			return -1 * cmp.Compare(len(a), len(b))
		})
		for i, newFileName := range newFileNames {
			verb := "KEEP"
			if i != 0 {
				if dryrun {
					verb = "DROPPED"
				} else {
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
}

func removeParenthesized(dupes map[string][]string, logger slog.Logger, database db.DB, dryrun bool) {
	// var err error
	pattern := regexp.MustCompile(`\(.\)\....$`)
	for id, filenames := range dupes {
		for _, filename := range filenames {
			verb := "KEEP"
			if pattern.MatchString(filename) {
				verb = "DROPPED"
			}
			fmt.Printf("%s: %s %s\n", id, verb, filename)
		}
	}
}
