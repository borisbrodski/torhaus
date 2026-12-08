package main

import "testing"

func TestRoomsForDefaultsToTheProxyRoom(t *testing.T) {
	p := &proxy{setup: Setup{
		RoomID: "!only:test",
		Agents: map[string]Account{
			"hermes": {UserID: "@hermes:test", Token: "t"},
		},
	}}
	if !p.roomAllowed("@hermes:test", "!only:test") {
		t.Fatal("the account with no list must keep the proxy's own room")
	}
	if p.roomAllowed("@hermes:test", "!other:test") {
		t.Fatal("the account with no list must not gain a second room")
	}
}

func TestRoomsForArePerAccount(t *testing.T) {
	p := &proxy{setup: Setup{
		RoomID: "!harness:test",
		Agents: map[string]Account{
			"hermes":   {UserID: "@hermes:test", Rooms: []string{"!harness:test", "!shared:test"}},
			"research": {UserID: "@research:test", Rooms: []string{"!shared:test"}},
		},
	}}
	if !p.roomAllowed("@hermes:test", "!harness:test") || !p.roomAllowed("@hermes:test", "!shared:test") {
		t.Fatal("the harness must reach its own room and the shared room")
	}
	if p.roomAllowed("@hermes:test", "!elsewhere:test") {
		t.Fatal("the harness must not reach a room it was not given")
	}
	if !p.roomAllowed("@research:test", "!shared:test") {
		t.Fatal("the research agent must reach the shared room")
	}
	if p.roomAllowed("@research:test", "!harness:test") {
		t.Fatal("the research agent must not reach the harness room")
	}
}

func TestRestrictSyncRoomsDropsWhatIsNotAllowed(t *testing.T) {
	p := &proxy{setup: Setup{
		RoomID: "!shared:test",
		Agents: map[string]Account{
			"research": {UserID: "@research:test", Rooms: []string{"!shared:test"}},
		},
	}}
	doc := map[string]any{
		"rooms": map[string]any{
			"join": map[string]any{
				"!shared:test":  map[string]any{},
				"!harness:test": map[string]any{},
			},
			"invite": map[string]any{
				"!secret:test": map[string]any{},
			},
		},
	}
	p.restrictSyncRooms(doc, "@research:test")
	join := doc["rooms"].(map[string]any)["join"].(map[string]any)
	if _, ok := join["!harness:test"]; ok {
		t.Fatal("a joined room outside the list was still in the sync")
	}
	if _, ok := join["!shared:test"]; !ok {
		t.Fatal("the allowed room was dropped")
	}
	invite := doc["rooms"].(map[string]any)["invite"].(map[string]any)
	if len(invite) != 0 {
		t.Fatal("an invite to another room was still in the sync")
	}
}
