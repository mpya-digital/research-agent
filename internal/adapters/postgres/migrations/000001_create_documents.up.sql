create table documents (
    source       text not null,
    external_id  text not null,
    title        text not null,
    summary      text not null,
    content      text not null,
    url          text not null,
    authors      text[] not null,
    published_at timestamptz,
    metadata     jsonb not null,
    fetched_at   timestamptz not null default now(),
    primary key (source, external_id)
);
