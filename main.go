// gh-glance is a global pull-request dashboard for GitHub CLI.
// FEATURE: Command Entry Point
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/gennaro-tedesco/gh-glance/internal/app"
	"github.com/gennaro-tedesco/gh-glance/internal/config"
	ghapi "github.com/gennaro-tedesco/gh-glance/internal/github"
	"github.com/gennaro-tedesco/gh-glance/internal/store"
)

const version = "0.1.0-dev"

func main() {
	hostname := flag.String("hostname", defaultHost(), "GitHub hostname")
	noCache := flag.Bool("no-cache", false, "disable local cache reads and writes")
	clearCache := flag.Bool("clear-cache", false, "clear cache for the active host and account")
	showVersion := flag.Bool("version", false, "print version")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	configPath, err := config.Path()
	if err != nil {
		exit(err)
	}
	value, err := config.Load(configPath)
	if err != nil {
		exit(err)
	}
	client, err := ghapi.NewClient(*hostname)
	if err != nil {
		exit(err)
	}
	if *clearCache {
		clearAccountCache(client)
		return
	}
	program := tea.NewProgram(app.New(client, value, configPath, *noCache))
	if _, err := program.Run(); err != nil {
		exit(err)
	}
}

func clearAccountCache(client *ghapi.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	account, err := client.Identity(ctx)
	if err != nil {
		exit(err)
	}
	path, err := store.CachePath(account)
	if err != nil {
		exit(err)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		exit(err)
	}
	fmt.Printf("cleared cache for @%s on %s\n", account.Login, account.Host)
}

func defaultHost() string {
	if value := os.Getenv("GH_HOST"); value != "" {
		return value
	}
	return "github.com"
}

func exit(err error) {
	fmt.Fprintln(os.Stderr, "gh-glance:", err)
	os.Exit(1)
}
