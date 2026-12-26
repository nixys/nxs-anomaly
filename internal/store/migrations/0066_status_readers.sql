CREATE TABLE nxs_status_readers (
 page text NOT NULL, email text NOT NULL,
 challenge text, requested timestamptz NOT NULL DEFAULT now(),
 session_hash text, expires timestamptz, component text,
 PRIMARY KEY (page,email)
);
CREATE UNIQUE INDEX nxs_status_session ON nxs_status_readers(page,session_hash) WHERE session_hash IS NOT NULL;
CREATE INDEX nxs_status_recent ON nxs_status_readers(page,requested);
CREATE TABLE nxs_status_mail (
 page text NOT NULL, email text NOT NULL, post text NOT NULL,
 attempts int NOT NULL DEFAULT 0, due timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(page,email,post),
 FOREIGN KEY(page,email) REFERENCES nxs_status_readers ON DELETE CASCADE
);
CREATE INDEX nxs_status_due ON nxs_status_mail(due) WHERE attempts < 5;
CREATE UNIQUE INDEX nxs_status_all_pages ON nxs_operations(id) WHERE kind IN ('page','restricted_page');
DROP INDEX nxs_status_access;
