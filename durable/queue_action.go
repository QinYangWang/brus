package durable

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

type QueueRequest struct {
	Action, Key, Run string
}

func (r *Runtime) QueuedInput(ctx context.Context, session string, req QueueRequest) (out []Submission, err error) {
	type queueRef struct {
		steer bool
		pos   int64
	}
	err = r.tx(ctx, func(t *sql.Tx) error {
		if req.Action != "list" && req.Action != "take" && req.Action != "first" {
			return errors.New("invalid queue action")
		}
		if req.Action == "first" && req.Key == "" {
			return errors.New("missing queue item")
		}
		rows, e := t.Query(`SELECT key,prompt,coalesce(images,''),steer,pos FROM (
 SELECT key, prompt,images,1 AS steer,run,rowid AS pos FROM steering WHERE session=? AND consumed=0 AND key NOT GLOB 'child:*' AND key NOT GLOB 'process:*'
 UNION ALL SELECT key,prompt,images,0,'',rowid FROM inbox WHERE session=? AND wake<=unixepoch()
) WHERE (?='' OR key=?) AND (?='' OR ?<>'' OR coalesce(run,'')='' OR coalesce(run,'')=?) ORDER BY steer DESC,pos`, session, session, req.Key, req.Key, req.Run, req.Key, req.Run)
		if e != nil {
			return e
		}
		total, count := 0, 0
		var refs []queueRef
		for rows.Next() {
			var m Submission
			var raw string
			var pos int64
			if e = rows.Scan(&m.Key, &m.Prompt, &raw, &m.Steer, &pos); e != nil {
				rows.Close()
				return e
			}
			if req.Action == "take" {
				m.Images = unmarshalSubmissionImages(raw)
				itemText, itemImages := len(m.Prompt)+2, len(m.Images)
				if len(out) > 0 && (total+itemText > (128<<10)+2 || count+itemImages > 4) {
					break
				}
				total += itemText
				count += itemImages
				refs = append(refs, queueRef{steer: m.Steer, pos: pos})
				out = append(out, m)
				if req.Key != "" {
					break
				}
			} else {
				runes := []rune(strings.TrimSpace(m.Prompt))
				m.Prompt = string(runes[:min(180, len(runes))])
				refs = append(refs, queueRef{steer: m.Steer, pos: pos})
				out = append(out, m)
			}
		}
		if e = rows.Err(); e != nil {
			rows.Close()
			return e
		}
		rows.Close()
		if req.Action == "list" || len(out) == 0 {
			return nil
		}
		for i, m := range out {
			table := "inbox"
			if refs[i].steer {
				table = "steering"
			}
			if req.Action == "first" {
				_, e = t.Exec("UPDATE "+table+" SET rowid=(SELECT coalesce(min(rowid),0)-1 FROM "+table+" WHERE session=?) WHERE session=? AND key=?", session, session, m.Key)
			} else {
				_, e = t.Exec("DELETE FROM "+table+" WHERE session=? AND rowid=?", session, refs[i].pos)
			}
			if e != nil {
				return e
			}
		}
		return (job{Session: session}).event(t, "submission.queue_updated", "")
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
