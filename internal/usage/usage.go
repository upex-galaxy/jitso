// Package usage sums the token counts of a Claude Code transcript: one JSONL
// stream in, the last usage of every message id summed out.
package usage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
)

// Totals is the sum of the token fields of a transcript and, once the
// subagent transcripts are added, of the whole session. Its JSON form is the
// tokens field of the end event.
type Totals struct {
	Input         int64 `json:"input"`
	CacheWrite    int64 `json:"cache_write"`
	CacheRead     int64 `json:"cache_read"`
	Output        int64 `json:"output"`
	Messages      int   `json:"messages"`
	SubagentFiles int   `json:"subagent_files"`

	// ByModel are the same counts per model (the model of each message; ""
	// for a message that records none), with the cache writes split by TTL.
	// It is what a price is applied to; it is not part of the JSON.
	ByModel map[string]*Use `json:"-"`
}

// Use is the tokens one model used.
type Use struct {
	Input        int64
	CacheWrite5m int64
	CacheWrite1h int64
	CacheRead    int64
	Output       int64
}

// Empty reports whether the model used no token at all.
func (u *Use) Empty() bool {
	return u == nil || *u == Use{}
}

func (u *Use) add(o *Use) {
	u.Input += o.Input
	u.CacheWrite5m += o.CacheWrite5m
	u.CacheWrite1h += o.CacheWrite1h
	u.CacheRead += o.CacheRead
	u.Output += o.Output
}

// Models are the models of ByModel, sorted by name.
func (t Totals) Models() []string {
	names := make([]string, 0, len(t.ByModel))
	for name := range t.ByModel {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Add folds another stream's totals into t. SubagentFiles is not summed: the
// caller counts the files it reads.
func (t *Totals) Add(o Totals) {
	t.Input += o.Input
	t.CacheWrite += o.CacheWrite
	t.CacheRead += o.CacheRead
	t.Output += o.Output
	t.Messages += o.Messages
	for model, use := range o.ByModel {
		if t.ByModel == nil {
			t.ByModel = map[string]*Use{}
		}
		if t.ByModel[model] == nil {
			t.ByModel[model] = &Use{}
		}
		t.ByModel[model].add(use)
	}
}

type fields struct {
	Input         int64 `json:"input_tokens"`
	CacheWrite    int64 `json:"cache_creation_input_tokens"`
	CacheRead     int64 `json:"cache_read_input_tokens"`
	Output        int64 `json:"output_tokens"`
	CacheCreation *struct {
		Write5m int64 `json:"ephemeral_5m_input_tokens"`
		Write1h int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

// use is the tokens of one message by TTL: the 1 hour part of the cache
// writes when the transcript splits them, everything else counted at the 5
// minute price.
func (f fields) use() *Use {
	u := &Use{Input: f.Input, CacheRead: f.CacheRead, Output: f.Output, CacheWrite5m: f.CacheWrite}
	if c := f.CacheCreation; c != nil && c.Write5m+c.Write1h > 0 {
		u.CacheWrite1h = min(c.Write1h, f.CacheWrite)
		u.CacheWrite5m = f.CacheWrite - u.CacheWrite1h
	}
	return u
}

type line struct {
	Message struct {
		ID    string  `json:"id"`
		Model string  `json:"model"`
		Usage *fields `json:"usage"`
	} `json:"message"`
}

type message struct {
	model string
	usage fields
}

// Sum reads one JSONL stream and keeps the last message.usage of each
// message.id: the transcript repeats a message once per content block and the
// later line holds the final counts. A line that is not JSON, or has no id or
// no usage, adds nothing. Lines have no length limit.
func Sum(r io.Reader) (Totals, error) {
	last := map[string]message{}
	br := bufio.NewReader(r)
	for {
		raw, err := br.ReadBytes('\n')
		if raw = bytes.TrimSpace(raw); len(raw) > 0 {
			var l line
			if json.Unmarshal(raw, &l) == nil && l.Message.ID != "" && l.Message.Usage != nil {
				last[l.Message.ID] = message{model: l.Message.Model, usage: *l.Message.Usage}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Totals{}, err
		}
	}
	t := Totals{Messages: len(last), ByModel: map[string]*Use{}}
	for _, m := range last {
		f := m.usage
		t.Input += f.Input
		t.CacheWrite += f.CacheWrite
		t.CacheRead += f.CacheRead
		t.Output += f.Output
		if t.ByModel[m.model] == nil {
			t.ByModel[m.model] = &Use{}
		}
		t.ByModel[m.model].add(f.use())
	}
	return t, nil
}
