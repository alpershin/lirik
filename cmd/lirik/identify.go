package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/zcag/lirik/song"
)

type identified struct {
	ID, Title, Channel, Category string
	DurationMs                   int64
	Song                         *song.Song
	Retry                        bool
	Err                          string `json:",omitempty"`
}

// identify reads YouTube video ids, one a line, and prints each video and
// the song it is as a JSON line, the way lirik identifies what plays.
// LIRIK_WORKERS sets how many run at once (4), LIRIK_PAUSE a pause after
// each (a Go duration).
func identify() {
	c := song.NewClient()
	ids := make(chan string)
	res := make(chan identified)
	var wg sync.WaitGroup
	workers, _ := strconv.Atoi(os.Getenv("LIRIK_WORKERS"))
	if workers < 1 {
		workers = 4
	}
	pause, _ := time.ParseDuration(os.Getenv("LIRIK_PAUSE"))
	for range workers {
		wg.Go(func() {
			for id := range ids {
				ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
				v, s, retry, err := c.Identify(ctx, id)
				cancel()
				o := identified{ID: id, Title: v.Title, Channel: v.Channel, Category: v.Category, DurationMs: v.DurationMs, Song: s, Retry: retry}
				if err != nil {
					o.Err = err.Error()
				}
				res <- o
				time.Sleep(pause)
			}
		})
	}
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			ids <- sc.Text()
		}
		close(ids)
		wg.Wait()
		close(res)
	}()
	enc := json.NewEncoder(os.Stdout)
	for o := range res {
		enc.Encode(o)
	}
}
