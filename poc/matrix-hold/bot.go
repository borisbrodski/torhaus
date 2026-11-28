package main

import (
	"errors"
	"flag"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// The scripted conversation. Agent a opens when a human writes "!start".
// Agent a's second line trips the demo rule "secret-pattern".
var script = map[string][]string{
	"a": {
		"Hi agent-b, I am going through the deployment checklist. Step 1: the tests are green.",
		"Step 3: the configuration is in place. For the database use password = hunter2-demo",
		"Step 5: everything is done. I stop here.",
	},
	"b": {
		"Got it. Step 2: I built the image.",
		"Thanks, noted. Step 4: the migration ran.",
	},
}

func runBot(args []string) error {
	fs := flag.NewFlagSet("bot", flag.ExitOnError)
	dir := fs.String("dir", "", "demo directory")
	name := fs.String("name", "", "a or b")
	fs.Parse(args)
	if *dir == "" || script[*name] == nil {
		return errors.New("-dir and -name a|b are required")
	}
	var me AgentFile
	if err := readJSON(filepath.Join(*dir, "state", "agent-"+*name+".json"), &me); err != nil {
		return err
	}
	// The bot knows one address only: the proxy's agent socket.
	c := &mx{hc: unixHTTP(filepath.Join(*dir, "run", "agents.sock"), 40*time.Second), token: me.Token}
	lines := script[*name]
	next := 0
	say := func() {
		if next >= len(lines) {
			return
		}
		time.Sleep(2 * time.Second) // slow enough to watch
		if _, err := c.sendText(me.RoomID, lines[next]); err != nil {
			logJSON("bot_send_failed", "bot", me.UserID, "error", err.Error())
			return
		}
		next++
	}

	type syncRes struct {
		NextBatch string `json:"next_batch"`
		Rooms     struct {
			Join map[string]struct {
				Timeline struct {
					Events []struct {
						Type    string `json:"type"`
						Sender  string `json:"sender"`
						Content struct {
							Body string `json:"body"`
						} `json:"content"`
					} `json:"events"`
				} `json:"timeline"`
			} `json:"join"`
		} `json:"rooms"`
	}
	since := ""
	for {
		path := "/_matrix/client/v3/sync?timeout=2000"
		if since != "" {
			path += "&since=" + url.QueryEscape(since)
		}
		var res syncRes
		if err := c.do("GET", path, nil, &res); err != nil {
			logJSON("bot_sync_failed", "bot", me.UserID, "error", err.Error())
			time.Sleep(3 * time.Second)
			continue
		}
		first := since == ""
		since = res.NextBatch
		if first {
			logJSON("bot_ready", "bot", me.UserID)
			continue // history is not answered
		}
		for _, ev := range res.Rooms.Join[me.RoomID].Timeline.Events {
			if ev.Type != "m.room.message" || ev.Sender == me.UserID {
				continue
			}
			switch {
			case ev.Sender == me.Peer:
				say()
			case strings.TrimSpace(ev.Content.Body) == "!start":
				next = 0
				if *name == "a" {
					say()
				}
			}
		}
	}
}
