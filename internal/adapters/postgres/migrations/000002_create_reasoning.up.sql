-- RA-54: prompts, approved question sets, questions and their vectors.
create extension if not exists vector;

create table prompts (
    id         uuid primary key default gen_random_uuid(),
    text       text not null,
    created_at timestamptz not null default now()
);

-- A set is created when the user approves it and never changes after that.
create table question_sets (
    id          uuid primary key default gen_random_uuid(),
    prompt_id   uuid not null references prompts (id),
    approved_at timestamptz not null default now()
);

create table questions (
    id         uuid primary key default gen_random_uuid(),
    set_id     uuid not null references question_sets (id),
    position   int not null,
    text       text not null,
    rationale  text not null,
    aspect     text not null,
    level      text not null check (level in ('core', 'deeper', 'peripheral')),
    origin     text not null check (origin in ('generated', 'edited', 'added')),
    status     text not null default 'queued' check (status in ('queued', 'processing', 'done', 'failed')),
    error      text,
    updated_at timestamptz not null default now(),
    unique (set_id, position)
);

-- One row per question per embedding model. The vector has no fixed size, so
-- models can be switched or run side by side without schema changes; vectors
-- are only ever compared within one model. vector_dims(embedding) gives the
-- size.
create table question_embeddings (
    question_id uuid not null references questions (id),
    model       text not null,
    embedding   vector not null,
    created_at  timestamptz not null default now(),
    primary key (question_id, model)
);
