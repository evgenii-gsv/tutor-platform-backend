CREATE TABLE app_users (
    id uuid PRIMARY KEY,
    email_normalized text NOT NULL UNIQUE,
    first_name text,
    last_name text,
    role text NOT NULL,
    teacher_id uuid,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX app_users_teacher_id ON app_users(teacher_id) WHERE teacher_id IS NOT NULL;

CREATE TABLE app_auth_identities (
    provider text NOT NULL,
    subject text NOT NULL,
    user_id uuid NOT NULL,
    PRIMARY KEY (provider, subject),
    UNIQUE (provider, user_id)
);
