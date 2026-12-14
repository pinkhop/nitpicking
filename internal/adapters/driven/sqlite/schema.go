package sqlite

const schemaVersion = 1

var protectedTables = []string{
	"workspace_meta",
	"operations",
	"tickets",
	"ticket_labels",
	"ticket_relationships",
	"ticket_comments",
	"local_claims",
}

var schemaDDL = []string{
	`CREATE TABLE workspace_meta (
		key TEXT PRIMARY KEY,
		val_text TEXT,
		val_int INTEGER,
		val_blob BLOB,
		row_mac BLOB NOT NULL
	);`,
	`CREATE TABLE operations (
		op_id TEXT PRIMARY KEY,
		seq INTEGER NOT NULL,
		op_blob BLOB NOT NULL,
		row_mac BLOB NOT NULL
	);`,
	`CREATE INDEX idx_operations_seq ON operations(seq);`,
	`CREATE TABLE tickets (
		ticket_id TEXT PRIMARY KEY,
		title TEXT NOT NULL,
		description TEXT NOT NULL,
		acceptance_criteria TEXT NOT NULL,
		priority TEXT NOT NULL,
		state TEXT NOT NULL,
		author TEXT NOT NULL,
		parent TEXT,
		created_at_ms INTEGER NOT NULL,
		row_mac BLOB NOT NULL
	);`,
	`CREATE TABLE ticket_labels (
		pk TEXT PRIMARY KEY,
		ticket_id TEXT NOT NULL,
		key TEXT NOT NULL,
		value TEXT NOT NULL,
		row_mac BLOB NOT NULL
	);`,
	`CREATE TABLE ticket_relationships (
		pk TEXT PRIMARY KEY,
		kind TEXT NOT NULL,
		a_id TEXT NOT NULL,
		b_id TEXT NOT NULL,
		value TEXT NOT NULL,
		row_mac BLOB NOT NULL
	);`,
	`CREATE TABLE ticket_comments (
		comment_id TEXT PRIMARY KEY,
		ticket_id TEXT NOT NULL,
		author TEXT NOT NULL,
		body TEXT NOT NULL,
		created_at_ms INTEGER NOT NULL,
		row_mac BLOB NOT NULL
	);`,
	`CREATE TABLE local_claims (
		ticket_id TEXT PRIMARY KEY,
		token_digest BLOB NOT NULL,
		claim_author TEXT NOT NULL,
		claimed_at_ms INTEGER NOT NULL,
		row_mac BLOB NOT NULL
	);`,
	`CREATE TABLE integrity_buckets (
		table_name TEXT NOT NULL,
		bucket_id INTEGER NOT NULL,
		bucket_mac BLOB NOT NULL,
		PRIMARY KEY (table_name, bucket_id)
	);`,
	`CREATE TABLE integrity_tables (
		table_name TEXT PRIMARY KEY,
		table_mac BLOB NOT NULL
	);`,
	`CREATE VIRTUAL TABLE tickets_fts USING fts5(
		ticket_id UNINDEXED,
		title,
		description,
		acceptance_criteria,
		author
	);`,
	`CREATE VIRTUAL TABLE comments_fts USING fts5(
		comment_id UNINDEXED,
		ticket_id UNINDEXED,
		author,
		body
	);`,
}
