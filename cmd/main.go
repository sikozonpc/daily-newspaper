package main

import (
	"fmt"
	"log/slog"
	"os"

	_ "github.com/joho/godotenv/autoload"
)

func main() {
	// JSON lines are what Laravel Cloud's log viewer can search.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	var err error
	switch command {
	case "serve":
		err = serve()
	case "migrate":
		err = migrate()
	case "edition":
		err = makePaper()
	default:
		err = fmt.Errorf("unknown command %q, want migrate, edition or nothing to serve", command)
	}

	if err != nil {
		slog.Error("command failed", "command", command, "err", err)
		os.Exit(1)
	}
}
