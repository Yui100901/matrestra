CREATE TABLE device_tls_settings (
 singleton INTEGER PRIMARY KEY CHECK(singleton=1),
 revision INTEGER NOT NULL CHECK(revision > 0),
 current_value BLOB NOT NULL,
 previous_value BLOB NOT NULL
) STRICT;
