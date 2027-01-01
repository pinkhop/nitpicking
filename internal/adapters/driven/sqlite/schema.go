package sqlite

// CurrentVersion is the SQLite PRAGMA user_version for the current workspace schema.
const CurrentVersion = 2

const schemaVersion = CurrentVersion

var protectedTables = []string{
	"workspace_meta",
	"operations",
	"tickets",
	"ticket_labels",
	"ticket_relationships",
	"ticket_comments",
	"local_claims",
	"workspace_tallies",
}

// schemaDDL declares the protected tables STRICT so that ordinary SQL cannot store a value
// of the wrong type, such as a text bucket_id. This does not replace the check of each row
// that is read, because anyone who can edit the file can also change the schema.
//
// STRICT already makes primary keys reject NULL. They are declared NOT NULL as well because
// an ordinary SQLite table accepts a NULL text key.
var schemaDDL = []string{
	`CREATE TABLE workspace_meta (
		key TEXT PRIMARY KEY NOT NULL,
		bucket_id INTEGER NOT NULL,
		val_text TEXT,
		val_int INTEGER,
		val_blob BLOB,
		row_mac BLOB NOT NULL
	) STRICT;`,
	`CREATE INDEX idx_workspace_meta_bucket ON workspace_meta(bucket_id, key);`,
	`CREATE TABLE operations (
		op_id TEXT PRIMARY KEY NOT NULL,
		bucket_id INTEGER NOT NULL,
		seq INTEGER NOT NULL,
		ticket_a TEXT NOT NULL,
		ticket_b TEXT,
		op_blob BLOB NOT NULL,
		row_mac BLOB NOT NULL
	) STRICT;`,
	`CREATE INDEX idx_operations_bucket ON operations(bucket_id, op_id);`,
	`CREATE INDEX idx_operations_seq ON operations(seq);`,
	`CREATE INDEX idx_operations_ticket_a_seq ON operations(ticket_a, seq);`,
	`CREATE INDEX idx_operations_ticket_b_seq ON operations(ticket_b, seq) WHERE ticket_b IS NOT NULL;`,
	`CREATE TABLE tickets (
		ticket_id TEXT PRIMARY KEY NOT NULL,
		bucket_id INTEGER NOT NULL,
		title TEXT NOT NULL,
		description TEXT NOT NULL,
		acceptance_criteria TEXT NOT NULL,
		priority TEXT NOT NULL,
		state TEXT NOT NULL,
		author TEXT NOT NULL,
		author_lower TEXT NOT NULL,
		parent TEXT,
		created_at_ms INTEGER NOT NULL,
		row_mac BLOB NOT NULL
	) STRICT;`,
	`CREATE INDEX idx_tickets_bucket ON tickets(bucket_id, ticket_id);`,
	`CREATE INDEX idx_tickets_state ON tickets(state);`,
	`CREATE INDEX idx_tickets_parent ON tickets(parent);`,
	`CREATE INDEX idx_tickets_priority ON tickets(priority);`,
	`CREATE INDEX idx_tickets_author_lower ON tickets(author_lower);`,
	`CREATE TABLE ticket_labels (
		pk TEXT PRIMARY KEY NOT NULL,
		bucket_id INTEGER NOT NULL,
		ticket_id TEXT NOT NULL,
		key_lower TEXT NOT NULL,
		key TEXT NOT NULL,
		value TEXT NOT NULL,
		row_mac BLOB NOT NULL
	) STRICT;`,
	`CREATE INDEX idx_ticket_labels_bucket ON ticket_labels(bucket_id, pk);`,
	`CREATE INDEX idx_ticket_labels_ticket ON ticket_labels(ticket_id);`,
	`CREATE INDEX idx_ticket_labels_key_lower_value ON ticket_labels(key_lower, value);`,
	`CREATE TABLE ticket_relationships (
		pk TEXT PRIMARY KEY NOT NULL,
		bucket_id INTEGER NOT NULL,
		kind TEXT NOT NULL,
		a_id TEXT NOT NULL,
		b_id TEXT NOT NULL,
		value TEXT NOT NULL,
		row_mac BLOB NOT NULL
	) STRICT;`,
	`CREATE INDEX idx_ticket_relationships_bucket ON ticket_relationships(bucket_id, pk);`,
	`CREATE INDEX idx_ticket_relationships_a ON ticket_relationships(a_id);`,
	`CREATE INDEX idx_ticket_relationships_b ON ticket_relationships(b_id);`,
	`CREATE TABLE ticket_comments (
		comment_id TEXT PRIMARY KEY NOT NULL,
		bucket_id INTEGER NOT NULL,
		ticket_id TEXT NOT NULL,
		ord INTEGER NOT NULL,
		author TEXT NOT NULL,
		author_lower TEXT NOT NULL,
		body TEXT NOT NULL,
		created_at_ms INTEGER NOT NULL,
		possibly_diverged_slots_json TEXT NOT NULL,
		row_mac BLOB NOT NULL
	) STRICT;`,
	`CREATE INDEX idx_ticket_comments_bucket ON ticket_comments(bucket_id, comment_id);`,
	`CREATE INDEX idx_ticket_comments_ticket_ord ON ticket_comments(ticket_id, ord);`,
	`CREATE TABLE local_claims (
		ticket_id TEXT PRIMARY KEY NOT NULL,
		bucket_id INTEGER NOT NULL,
		token_digest BLOB NOT NULL,
		claim_author TEXT NOT NULL,
		claimed_at_ms INTEGER NOT NULL,
		row_mac BLOB NOT NULL
	) STRICT;`,
	`CREATE INDEX idx_local_claims_bucket ON local_claims(bucket_id, ticket_id);`,
	`CREATE TABLE workspace_tallies (
		state TEXT PRIMARY KEY NOT NULL,
		bucket_id INTEGER NOT NULL,
		ticket_count INTEGER NOT NULL,
		comment_count INTEGER NOT NULL,
		row_mac BLOB NOT NULL
	) STRICT;`,
	`CREATE INDEX idx_workspace_tallies_bucket ON workspace_tallies(bucket_id, state);`,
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
}
