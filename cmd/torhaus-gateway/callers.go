package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ownSettings are the -for flags: what one caller's model is and how it is
// used, when that is not what the others use.
type ownSettings map[string][]string

func (o ownSettings) String() string { return "" }
func (o ownSettings) Set(v string) error {
	caller, kv, ok := strings.Cut(v, ".")
	if !ok || caller == "" || !strings.Contains(kv, "=") {
		return errors.New("want CALLER.SETTING=VALUE")
	}
	o[caller] = append(o[caller], kv)
	return nil
}

// withOwn is the gateway as one caller sees it. With settings of its own, it
// starts from none: a value that is not named is the model's or the caller's,
// never the other agent's.
func (g *gateway) withOwn(caller string, own []string) (*gateway, error) {
	c := g.as(caller)
	if len(own) == 0 {
		return c, nil
	}
	c.thinking, c.temp, c.topK, c.topP, c.preserveThinking, c.parallelTools = "", -1, 0, 0, false, ""
	c.thinkMost, c.maxAnswer, c.contextLength, c.known = 0, 8192, 0, &lengthCache{}
	for _, kv := range own {
		k, v, _ := strings.Cut(kv, "=")
		var err error
		switch k {
		case "upstream":
			c.upstream = strings.TrimRight(v, "/")
		case "model":
			c.model = v
		case "thinking":
			c.thinking = v
		case "thinking-budget":
			c.thinkMost, err = strconv.Atoi(v)
		case "temperature":
			c.temp, err = strconv.ParseFloat(v, 64)
		case "top-k":
			c.topK, err = strconv.Atoi(v)
		case "top-p":
			c.topP, err = strconv.ParseFloat(v, 64)
		case "preserve-thinking":
			c.preserveThinking, err = strconv.ParseBool(v)
		case "parallel-tool-calls":
			c.parallelTools = v
		case "max-answer":
			c.maxAnswer, err = strconv.Atoi(v)
		case "context-length":
			c.contextLength, err = strconv.Atoi(v)
		default:
			err = errors.New("no such setting")
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", kv, err)
		}
	}
	if c.upstream != g.upstream {
		c.auth = "" // the key belongs to the other service
	}
	return c, nil
}
