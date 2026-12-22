CREATE TABLE IF NOT EXISTS workspace(id TEXT PRIMARY KEY, root TEXT UNIQUE NOT NULL);
CREATE TABLE IF NOT EXISTS session(id TEXT PRIMARY KEY, workspace TEXT REFERENCES workspace, title TEXT, model TEXT, created INTEGER DEFAULT(unixepoch()));
-- Submission and run have a one-to-one mapping.
CREATE TABLE IF NOT EXISTS run(id TEXT PRIMARY KEY, session TEXT REFERENCES session, key TEXT NOT NULL, prompt TEXT, status TEXT, created INTEGER DEFAULT(unixepoch()), finished INTEGER, UNIQUE(session,key));
CREATE UNIQUE INDEX IF NOT EXISTS one_active ON run(session) WHERE finished IS NULL;
CREATE TABLE IF NOT EXISTS task(id TEXT PRIMARY KEY, run TEXT REFERENCES run, kind TEXT, input TEXT, policy TEXT, state TEXT, attempt INTEGER DEFAULT 0, approved INTEGER DEFAULT 0);
CREATE INDEX IF NOT EXISTS ready ON task(state,run);
CREATE TABLE IF NOT EXISTS entry(id INTEGER PRIMARY KEY, session TEXT REFERENCES session, run TEXT REFERENCES run, body TEXT, tokens INTEGER, stop TEXT);
CREATE INDEX IF NOT EXISTS history ON entry(session,id);
CREATE TABLE IF NOT EXISTS event(seq INTEGER PRIMARY KEY, session TEXT REFERENCES session, run TEXT, task TEXT, kind TEXT, data TEXT, created INTEGER DEFAULT(unixepoch()));
CREATE INDEX IF NOT EXISTS cursor ON event(session,seq);
PRAGMA user_version=1;
