-- The runner creates the user_management schema and sets search_path to it.
CREATE TABLE users (
    id      text PRIMARY KEY CHECK (id ~ '^USER-[0-9A-HJKMNP-TV-Z]{10}$'),
    issuer  text NOT NULL CHECK (issuer <> ''),
    subject text NOT NULL CHECK (subject <> ''),
    email   text NOT NULL CHECK (email <> ''),
    UNIQUE (issuer, subject)
);
