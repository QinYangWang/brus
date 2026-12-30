package durable

import (
	"bytes"
	"encoding/json"

	"github.com/QinYangWang/brus/ai"
)

func (e Entry) MarshalJSON() ([]byte, error) {
	type alias Entry
	raw := json.RawMessage("null")
	if e.Message != nil {
		b, err := ai.MarshalMessage(e.Message)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	return json.Marshal(struct {
		Message json.RawMessage
		*alias
	}{Message: raw, alias: (*alias)(&e)})
}

func (e *Entry) UnmarshalJSON(data []byte) error {
	type alias Entry
	var w struct {
		Message json.RawMessage
		*alias
	}
	w.alias = (*alias)(e)
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	raw := bytes.TrimSpace(w.Message)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		e.Message = nil
		return nil
	}
	m, err := ai.UnmarshalMessage(raw)
	if err != nil {
		return err
	}
	e.Message = m
	return nil
}
