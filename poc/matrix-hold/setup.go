package main

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func runSetup(args []string) error {
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	dir := fs.String("dir", "", "demo directory (holds synapse/, run/, state/, secrets/)")
	server := fs.String("server-name", "", "homeserver name")
	human := fs.String("human", "boris", "localpart of the human account")
	// The installer keeps the human's password outside this directory, so a
	// reinstall does not move the login out from under a person who has it
	// written down. Empty means "make one up", which is what a bare setup does.
	humanPassword := fs.String("human-password", "", "password for the human account (default: a fresh random one)")
	fs.Parse(args)
	if *dir == "" || *server == "" {
		return errors.New("-dir and -server-name are required")
	}
	stateFile := filepath.Join(*dir, "state", "setup.json")
	if _, err := os.Stat(stateFile); err == nil {
		return fmt.Errorf("%s exists: already set up", stateFile)
	}
	secretB, err := os.ReadFile(filepath.Join(*dir, "secrets", "registration-secret"))
	if err != nil {
		return err
	}
	secret := strings.TrimSpace(string(secretB))
	hc := unixHTTP(filepath.Join(*dir, "synapse", "run", "main.sock"), 60*time.Second)
	anon := &mx{hc: hc}

	register := func(local, password string, admin bool) (Account, error) {
		var n struct {
			Nonce string `json:"nonce"`
		}
		if err := anon.do("GET", "/_synapse/admin/v1/register", nil, &n); err != nil {
			return Account{}, err
		}
		role := "notadmin"
		if admin {
			role = "admin"
		}
		mac := hmac.New(sha1.New, []byte(secret))
		mac.Write([]byte(n.Nonce + "\x00" + local + "\x00" + password + "\x00" + role))
		var out struct {
			UserID string `json:"user_id"`
			Token  string `json:"access_token"`
		}
		err := anon.do("POST", "/_synapse/admin/v1/register", map[string]any{
			"nonce": n.Nonce, "username": local, "password": password,
			"admin": admin, "mac": hex.EncodeToString(mac.Sum(nil)),
		}, &out)
		return Account{UserID: out.UserID, Token: out.Token}, err
	}

	torhaus, err := register("torhaus", randHex(24), true)
	if err != nil {
		return fmt.Errorf("register torhaus: %w", err)
	}
	humanPw := *humanPassword
	if humanPw == "" {
		humanPw = randHex(10)
	}
	humanAcc, err := register(*human, humanPw, false)
	if err != nil {
		return fmt.Errorf("register human: %w", err)
	}
	pwFile := filepath.Join(*dir, "secrets", "human-password.txt")
	if err := os.WriteFile(pwFile, []byte(humanPw+"\n"), 0o600); err != nil {
		return err
	}
	// The token from registration is not needed: the human logs in with Element.
	_ = (&mx{hc: hc, token: humanAcc.Token}).do("POST", "/_matrix/client/v3/logout", map[string]any{}, nil)

	agents := map[string]Account{}
	for _, name := range []string{"a", "b"} {
		acc, err := register("agent-"+name, randHex(24), false)
		if err != nil {
			return fmt.Errorf("register agent-%s: %w", name, err)
		}
		agents[name] = acc
	}

	th := &mx{hc: hc, token: torhaus.Token}
	var room struct {
		RoomID string `json:"room_id"`
	}
	err = th.do("POST", "/_matrix/client/v3/createRoom", map[string]any{
		"name":   "Torhaus demo",
		"topic":  "Two agents talk; flagged messages are held until a human reacts",
		"preset": "private_chat",
		"invite": []string{humanAcc.UserID, agents["a"].UserID, agents["b"].UserID},
		"power_level_content_override": map[string]any{
			// The creator (the Torhaus account) has full power by itself in current
			// room versions and must not be listed here.
			"users":  map[string]any{humanAcc.UserID: 50},
			"redact": 50,
		},
	}, &room)
	if err != nil {
		return fmt.Errorf("create room: %w", err)
	}
	for name, acc := range agents {
		c := &mx{hc: hc, token: acc.Token}
		if err := c.do("POST", "/_matrix/client/v3/rooms/"+url.PathEscape(room.RoomID)+"/join", map[string]any{}, nil); err != nil {
			return fmt.Errorf("join agent-%s: %w", name, err)
		}
	}
	// Put the human into the room right away, so it is there at first login.
	if err := th.do("POST", "/_synapse/admin/v1/join/"+url.PathEscape(room.RoomID), map[string]any{"user_id": humanAcc.UserID}, nil); err != nil {
		fmt.Fprintln(os.Stderr, "note: could not join the human directly, an invite is waiting instead:", err)
	}

	s := Setup{ServerName: *server, Torhaus: torhaus, Approvers: []string{humanAcc.UserID}, Agents: agents, RoomID: room.RoomID}
	if err := writeJSON(stateFile, s); err != nil {
		return err
	}
	for name, acc := range agents {
		peer := "b"
		if name == "b" {
			peer = "a"
		}
		af := AgentFile{Name: name, UserID: acc.UserID, Token: acc.Token, RoomID: room.RoomID, Peer: agents[peer].UserID}
		if err := writeJSON(filepath.Join(*dir, "state", "agent-"+name+".json"), af); err != nil {
			return err
		}
	}
	fmt.Println("setup done")
	fmt.Println("  room:   ", room.RoomID)
	fmt.Println("  human:  ", humanAcc.UserID, "(password in", pwFile+")")
	fmt.Println("  agents: ", agents["a"].UserID, agents["b"].UserID)
	return nil
}
