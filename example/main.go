package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/bclswl0827/heligo"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	path := "testdata.mseed"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	provider := &dataProviderImpl{reader: f}
	if err := provider.next(); err != nil {
		return err
	}
	heli, err := heligo.New(provider, 24*time.Hour, 15*time.Minute)
	if err != nil {
		return err
	}
	return heli.RenderFile(context.Background(), provider.header.StartTime, heligo.RenderOptions{
		Width: 1000, Height: 1000, ScaleFactor: 500, Sampling: heligo.MinMax,
	}, "out.svg")
}
