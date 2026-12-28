create table if not exists learners(
  id text primary key, name text not null default '', cohort text, simulated boolean not null default false, created_at timestamptz not null default now());
create table if not exists cohorts(
  code text primary key, name text not null, owner text not null, simulated boolean not null default false,
  assignment jsonb, created_at timestamptz not null default now());
create table if not exists scenarios(
  id text primary key, author text not null, title text not null, fault text not null, agent text not null, payload jsonb not null, report jsonb,
  rounds int not null default 1, created_at timestamptz not null default now());
create table if not exists shifts(
  id text primary key, learner text not null, cohort text, mode text not null, state jsonb not null, summary jsonb not null,
  ended boolean not null default false, started_at timestamptz not null default now(), updated_at timestamptz not null default now());
create index if not exists shifts_learner on shifts(learner, started_at desc);
create table if not exists events(
  shift text not null, seq int not null, type text not null, at bigint not null, data jsonb not null, primary key(shift, seq));
create table if not exists decisions(
  shift text not null, card int not null, learner text not null, cohort text, scenario text not null, fault text not null default '',
  faulty boolean not null, stopped boolean not null, verdict text not null, result text not null, rationale text not null default '',
  opened int not null default 0, questions int not null default 0, ms bigint not null default 0, live boolean not null default false,
  ai_verdict text, ai_correct boolean, judgement jsonb, simulated boolean not null default false, at timestamptz not null default now(),
  primary key(shift, card));
create index if not exists decisions_learner on decisions(learner, at);
create index if not exists decisions_cohort on decisions(cohort);
create table if not exists ai_usage(
  day date not null, purpose text not null, model text not null, calls int not null default 0, tokens_in bigint not null default 0,
  tokens_out bigint not null default 0, usd double precision not null default 0, ms bigint not null default 0, primary key(day, purpose, model));
create table if not exists records(
  id text primary key, learner text not null, payload text not null, signature text not null, key_id text not null, revoked boolean not null default false,
  issued_at timestamptz not null default now());
create index if not exists shifts_daily on shifts((state->>'day')) where mode='daily';
alter table decisions add column if not exists confidence int;
