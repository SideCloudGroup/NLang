CREATE TABLE entries (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    abbr varchar(128) COLLATE "C" NOT NULL CHECK (char_length(abbr) > 0),
    value varchar(512) COLLATE "C" NOT NULL CHECK (char_length(value) > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (abbr, value)
);

CREATE INDEX entries_updated_idx ON entries (updated_at DESC, id DESC);
