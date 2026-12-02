package main

import (
	"context"
	"os"

	"github.com/7innng/mornstack/internal/ctl"
)

func main() {
	os.Exit(ctl.Run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}
