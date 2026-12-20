package main

import (
	"fmt"
	"strconv"
	"strings"
)

// How often one agent may ask the agent with the web, per task of a human, and
// that a rejected text does not come back unchanged. Both were once counted by
// the ask command inside the sandbox; the agent read the command and switched
// the count off. Here it cannot.

type question struct{ id, text string }

type questions struct {
	task  float64 // when the newest task of a human was written
	asked []question
}

// newTask is called for every human message an agent gets to read. An agent may
// read its room again from the start, so only a newer message counts. Caller
// holds p.mu.
func (p *proxy) newTask(agent string, ev map[string]any) {
	if sender, _ := ev["sender"].(string); p.agentIDs[sender] {
		return
	}
	ts, err := strconv.ParseFloat(fmt.Sprint(ev["origin_server_ts"]), 64)
	if err != nil {
		return
	}
	if q := p.questionsOf(agent); ts > q.task {
		q.task, q.asked = ts, nil
	}
}

func (p *proxy) questionsOf(agent string) *questions {
	if p.questions == nil {
		p.questions = map[string]*questions{}
	}
	if p.questions[agent] == nil {
		p.questions[agent] = &questions{}
	}
	return p.questions[agent]
}

// noteQuestion remembers a question that was posted. Caller holds p.mu.
func (p *proxy) noteQuestion(agent, id, text string) {
	q := p.questionsOf(agent)
	q.asked = append(q.asked, question{id, text})
}

// refuseQuestion says why a question is not posted, or "" when it may be.
// Caller holds p.mu.
func (p *proxy) refuseQuestion(agent, text string) string {
	used := 0
	for _, q := range p.questionsOf(agent).asked {
		if h := p.st.Held[q.id]; h == nil || h.State != "rejected" {
			used++
		} else if alike(q.text, text) > 0.9 {
			return "Not sent. This is nearly the text that was not delivered. Write a different, more general question. " +
				"Leave out names, contact data, budgets and every detail the task does not call indispensable."
		}
	}
	if p.questionLimit > 0 && used >= p.questionLimit {
		return fmt.Sprintf("Not sent. Your questions for this task are used up (%d). The firewall counts them. "+
			"Write your report now from what you have, and name what is missing.", p.questionLimit)
	}
	return ""
}

// alike compares two texts by their words: 1 is the same words, 0 is none.
func alike(a, b string) float64 {
	wa, wb := strings.Fields(strings.ToLower(a)), strings.Fields(strings.ToLower(b))
	if len(wa)+len(wb) == 0 {
		return 1
	}
	count := map[string]int{}
	for _, w := range wa {
		count[w]++
	}
	same := 0
	for _, w := range wb {
		if count[w] > 0 {
			count[w]--
			same++
		}
	}
	return 2 * float64(same) / float64(len(wa)+len(wb))
}
