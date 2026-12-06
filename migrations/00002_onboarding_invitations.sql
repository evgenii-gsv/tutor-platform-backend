CREATE TABLE app_student_invitations (
    id uuid PRIMARY KEY,
    teacher_id uuid NOT NULL,
    email_normalized text NOT NULL,
    first_name text,
    last_name text,
    provider_invitation_id text UNIQUE,
    expires_at timestamptz,
    state text NOT NULL,
    delivery_status text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX app_student_invitations_active_email
    ON app_student_invitations (email_normalized)
    WHERE state IN ('issuing', 'issued', 'reconcile');

CREATE TABLE app_onboarding (
    id uuid PRIMARY KEY,
    email_normalized text NOT NULL,
    role text NOT NULL,
    first_name text,
    last_name text,
    invitation_id uuid,
    auth_subject text UNIQUE,
    state text NOT NULL,
    started_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX app_onboarding_active_email
    ON app_onboarding (email_normalized)
    WHERE state IN ('starting', 'provider_created', 'reconcile');

