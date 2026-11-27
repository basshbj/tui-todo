package main

import (
	"fmt"
	"os"

	"github.com/basshbj/tui-todo/internal/cli"
)

func main() {
	if err := cli.New().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "taskflow:", err)
		os.Exit(1)
	}
}
