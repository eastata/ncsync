package main

import (
	"errors"
	"os"
)

func dropFileCache(_ *os.File) error {
	return errors.New("cache eviction experiment requires Linux")
}
