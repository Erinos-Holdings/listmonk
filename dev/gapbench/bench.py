#!/usr/bin/env python3
"""dev/gapbench/bench.py -- time get-campaign-gmail-gap against its reference (integrations
GMAIL-GAP-SPEED-SPEC D3/I6). A dev tool, not a test; CI does not run it.

SCRATCH DATABASE ONLY. Never the dev database the DB tests use (listmonk-dev), never production.
Build the scratch database first (CREATE DATABASE gapbench on the dev Postgres, load schema.sql,
load dev/gapbench/seed.sql -- the commands are in seed.sql's header). This script creates nothing:
it PREPAREs the two statements in its own psql session and EXECUTEs them over the selections
below, printing both median times and IDENTICAL / DIFFERENT per selection (the statements' JSON
compared as text). It refuses a database that does not carry the seed's marker function.

  reference   dev/get-campaign-gmail-gap.reference.sql (the released statement before the rewrite)
  live        queries/campaigns.sql, -- name get-campaign-gmail-gap

usage
  python3 dev/gapbench/bench.py [--db gapbench] [--no-hash-merge | --both] [--runs 3] [--timeout 300]
  --db              the scratch database (default $GAPBENCH_DB, else gapbench)
  --no-hash-merge   SET enable_hashjoin and enable_mergejoin off (the planner's worst choice)
  --both            run normally, then with hash and merge joins off, and print the live
                    statement's off/normal ratio per selection (I6 wants every ratio at or under 3).
                    The reference cannot finish the large selections with the joins off; there the
                    live output is compared with the reference's output from the normal pass.
  --timeout         a run past it prints TIMEOUT (the reference with joins off needs a short one)
  --explain N       print EXPLAIN ANALYZE of the live statement for selection N and stop
psql runs as `docker exec -i dev-db-1 psql -U listmonk-dev` (override with $GAPBENCH_PSQL, a
space-separated command that accepts -d).
"""
import argparse
import os
import re
import statistics
import subprocess
import sys

FORK = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
REFERENCE = os.path.join(FORK, "dev", "get-campaign-gmail-gap.reference.sql")
LIVE = os.path.join(FORK, "queries", "campaigns.sql")
NAME = "get-campaign-gmail-gap"
NEVER = {"listmonk-dev", "listmonk", "postgres"}


def statement(path, name=NAME):
    """The named statement as goyesql reads it: whole-line comments dropped, lines trimmed."""
    out, cur = {}, None
    for line in open(path, encoding="utf-8"):
        s = line.strip(" \n")
        m = re.match(r"^\s*--\s*name\s*:\s*(.+?)\s*$", s)
        if m:
            cur = m.group(1)
            out[cur] = []
        elif s == "" or re.match(r"^\s*--", s):
            continue
        elif cur:
            out[cur].append(s)
    if name not in out:
        raise SystemExit(f"{path}: no -- name {name}")
    return " ".join(out[name]).strip().rstrip(";")


class DB:
    def __init__(self, name, timeout):
        if name in NEVER:
            raise SystemExit(f"refusing database {name!r}: scratch database only")
        self.name, self.timeout = name, timeout
        self.cmd = (os.environ.get("GAPBENCH_PSQL") or "docker exec -i dev-db-1 psql -U listmonk-dev").split()
        if self.psql("SELECT COUNT(*) FROM pg_proc WHERE proname = 'gapbench_h'").strip() != "1":
            raise SystemExit(f"database {name!r} carries no gapbench_h -- not a gapbench scratch database (load seed.sql)")

    def psql(self, sql, ok_timeout=False):
        r = subprocess.run(self.cmd + ["-X", "-q", "-At", "-d", self.name, "-v", "ON_ERROR_STOP=1"],
                           input=sql, capture_output=True, text=True)
        if r.returncode != 0:
            if ok_timeout and "statement timeout" in r.stderr:
                return None
            raise SystemExit(r.stderr[-3000:])
        return r.stdout

    def run(self, stmt, ids, frm, to, runs, off, explain=False):
        arr = "'{" + ",".join(map(str, ids)) + "}'"
        pre = f"SET statement_timeout = '{self.timeout}s';\n"
        if getattr(self, "generic", False):
            # The application PREPAREs this statement, so after five runs on a connection Postgres
            # may switch to the generic plan (parameters unknown) -- the plan that ran 17 s live.
            pre += "SET plan_cache_mode = force_generic_plan;\n"
        if off:
            pre += "SET enable_hashjoin = off;\nSET enable_mergejoin = off;\n"
        pre += f"PREPARE q(INT[], TIMESTAMPTZ, TIMESTAMPTZ) AS {stmt};\n"
        ex = f"EXECUTE q({arr}, '{frm}', '{to}');\n"
        if explain:
            return self.psql(pre + "EXPLAIN (ANALYZE, BUFFERS) " + ex)
        out = self.psql(pre + "\\timing on\n" + ex * runs, ok_timeout=True)
        if out is None:
            return None, None
        times = [float(x) for x in re.findall(r"Time: ([0-9.]+) ms", out)]
        data = [ln for ln in out.splitlines() if ln.startswith("{")]
        return data[0], statistics.median(times)


def selections(db):
    all_ids = [int(x) for x in db.psql("SELECT id FROM campaigns ORDER BY id").split()]
    by_list = {}
    for ln in db.psql("SELECT cl.list_id, c.id FROM campaigns c JOIN campaign_lists cl ON cl.campaign_id = c.id"
                      " WHERE NOT c.evergreen AND cl.list_id IS NOT NULL ORDER BY 1, 2").split():
        lst, c = ln.split("|")
        by_list.setdefault(int(lst), []).append(int(c))
    # A three-day range inside the views, anchored on the newest view (the seed's times are relative).
    a, b = db.psql("SELECT MAX(created_at) - INTERVAL '4 days', MAX(created_at) - INTERVAL '1 day' FROM campaign_views").strip().split("|")
    epoch, end = "1970-01-01", "2100-01-01"
    out = [("matrix: all ids, epoch..now", all_ids, epoch, end),
           ("all ids, 3-day range", all_ids, a, b),
           ("all ids, empty range", all_ids, "1970-01-01", "1970-01-02")]
    for lst in (5, 23, 49, 12, 6):
        out.append((f"list {lst}: its {len(by_list[lst])} ids", by_list[lst], epoch, end))
        out.append((f"list {lst}: one id", by_list[lst][:1], epoch, end))
    out.append(("edges 214-220 + 3, 50, 120, 99999", [214, 215, 216, 217, 218, 219, 220, 3, 50, 120, 99999], epoch, end))
    out.append(("every 9th id (mixed)", all_ids[::9], epoch, end))
    return out


def ms(t):
    return "TIMEOUT" if t is None else f"{t:8.0f}"


def bench(db, ref, live, sels, runs, off, fallback=None):
    """fallback: the reference's outputs from a normal pass, compared when the reference times out
    here (the output does not depend on the plan, only the time does)."""
    print(f"-- hash and merge joins {'OFF' if off else 'on'}, median of {runs}, db {db.name}")
    bad, live_t, ref_out = 0, [], []
    for i, (name, ids, frm, to) in enumerate(sels):
        r, tr = db.run(ref, ids, frm, to, runs, off)
        n, tn = db.run(live, ids, frm, to, runs, off)
        ref_out.append(r)
        note = ""
        if r is None and fallback is not None and fallback[i] is not None:
            r, note = fallback[i], " (reference timed out; compared with its joins-on output)"
        verdict = "n/a (reference timed out)" if r is None else ("IDENTICAL" if r == n else "DIFFERENT") + note
        if n is None or r is None or r != n:
            bad += 1
        print(f"{name:36s} reference {ms(tr)} ms   live {ms(tn)} ms   {verdict}")
        if r is not None and n is not None and r != n:
            print("   reference:", r[:300])
            print("   live:     ", n[:300])
        live_t.append(tn)
    print(f"selections not IDENTICAL: {bad}")
    return bad, live_t, ref_out


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--db", default=os.environ.get("GAPBENCH_DB", "gapbench"))
    g = ap.add_mutually_exclusive_group()
    g.add_argument("--no-hash-merge", action="store_true")
    g.add_argument("--both", action="store_true")
    ap.add_argument("--runs", type=int, default=3)
    ap.add_argument("--timeout", type=int, default=300, help="statement_timeout in seconds per run")
    ap.add_argument("--explain", type=int)
    ap.add_argument("--generic", action="store_true",
                    help="force the generic plan (what a prepared statement can fall to after five runs)")
    o = ap.parse_args()

    db = DB(o.db, o.timeout)
    db.generic = o.generic
    ref, live = statement(REFERENCE), statement(LIVE)
    if ref == live:
        raise SystemExit("the live statement equals the reference -- nothing to compare")
    sels = selections(db)
    if o.explain is not None:
        n, ids, frm, to = sels[o.explain]
        print(n)
        print(db.run(live, ids, frm, to, 1, o.no_hash_merge, explain=True))
        return 0
    if o.both:
        bad1, normal, ref_normal = bench(db, ref, live, sels, o.runs, False)
        print()
        bad2, worst, _ = bench(db, ref, live, sels, o.runs, True, fallback=ref_normal)
        print()
        print("-- live statement, hash and merge joins off / normal")
        over = 0
        for (name, *_), a, b in zip(sels, normal, worst):
            ratio = None if a is None or b is None else b / max(a, 1.0)
            flag = "" if ratio is not None and ratio <= 3 else "   OVER 3x"
            over += 1 if flag else 0
            print(f"{name:36s} {ms(a)} ms -> {ms(b)} ms   {'-' if ratio is None else f'{ratio:5.2f}x'}{flag}")
        print(f"selections over 3x: {over}")
        return 1 if bad1 or bad2 or over else 0
    bad, _, _ = bench(db, ref, live, sels, o.runs, o.no_hash_merge)
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
