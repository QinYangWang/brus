# SQLite Storage

Brus uses `modernc.org/sqlite` via `database/sql` with a single connection, WAL mode, foreign keys enabled, and a 3-second busy timeout. `schema.sql` initializes schema version 2 inside a transaction; existing version 1 databases migrate automatically while preserving prior rows. Databases newer than version 2 are rejected. An exclusive transaction on a sibling `.lock` database prevents multiple runtimes from opening the same database concurrently — do not delete or rename it while running. Use local disks only (avoid network shares and database hard links).

Before backing up or upgrading, stop all clients and servers and copy the database along with any `-wal` and `-shm` files into a private directory. Verify sessions and workspace paths on a copy before restoring. `:memory:` is intended for ephemeral runs and tests.

Up to 64 transactions may queue concurrently. Tool messages larger than 8 KiB — including base64 images returned by `ExecuteRich` tools such as `computer_screenshot` — are stored in `large_output` and joined on read without requiring a schema change. Event rows remain short and store only text summaries. In-memory and file-backed modes share identical SQL queries and conformance tests. `Runtime.Get` and `Put` store versioned documents keyed by `(namespace, key)` (version `0` creates; updates compare-and-increment).

## Provider Credentials

The default secret store is separate from SQLite. Each `provider/<id>` entry maps to `<ProvidersPath>.secrets/<sha256-hex>.enc`. The file format is `brus-v1` plus a zero byte, followed by a random nonce, ciphertext, and authentication tag produced by Go's `cipher.NewGCMWithRandomNonce`. AES-256-GCM associated data binds the header and full credential identifier. Writes go to a private temp file, `fsync`, and rename atomically. Unknown versions, tag mismatches, or missing master keys when ciphertexts exist fail closed.

Runtimes sharing a user configuration directory share `<UserConfigDir>/brus/keys/master.key`. First write generates a 32-byte random key and publishes it via hard link to prevent concurrent overwrites. Unix directories and files use `0700` and `0600` permissions; Windows relies on user-profile ACLs. Back up ciphertexts and master keys separately. The default store refuses to write credentials inside any registered workspace.
