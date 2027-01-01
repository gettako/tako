# Testing

Tako is tested on running clusters, not only in unit tests. A change that
touches deployment, routing, certificates, updates, backups or the WAF is
only counted as proven after it has run on a real master and worker, with
real domains and real traffic, and the result has been recorded with its
date and the exact build that was tested.

What that testing covers, in practice:

- Fresh installs and over-the-air updates of multi-node clusters, including
  updating while services keep serving traffic.
- Deploying applications, container images and Compose stacks from Git and
  from the console, with domains, HTTPS certificates, environment variables,
  volumes and databases.
- Rollback, stop and start, maintenance mode and its admin bypass link.
- Database backup and restore, encrypted cluster snapshots, and restoring
  them.
- The Fugu WAF addon in its Standard and Strict profiles: blocking attacks,
  bans that survive restarts, allowlists, and what each profile does and
  does not stop.
- The status pages of Tako Pro, on one computer with Traefik and a mail server
  for tests: the page on its own domain, services that are not chosen stay
  hidden, and subscribers get an email when a service goes down and when it is up
  again. The maintainer has also tried them on a real cluster, where they work.
  The build and the date of that test were not recorded.
- Alerts by email, so far only against a mail server for tests. An account of a
  real mail provider is still to be proven.
- Where a rare `503` comes from when the CPU is full, so far on one computer
  slowed down to the speed of a small server, on 1 January 2027 with Fugu
  `5350215` and Strict in Block mode. The logs of Traefik and Fugu named Fugu for
  each one: the request had waited 75 ms for its turn at CrowdSec, or, less
  often, had no verdict after 150 ms. The same test on a real server with 2 vCPU
  is still to be done.
- Failure cases on purpose: nodes going offline, containers stopping,
  certificates that cannot be issued, hosts under load.

Results are reported honestly, including partial passes: when only part of a
change could be proven live, the rest is recorded as still unproven rather
than claimed. The detailed internal record, with dates, builds and the
remaining checklist, is kept in a private repository because it names the
production infrastructure it was tested on. Published measurements, such as
the resource usage report, live in the documentation at
[docs.gettako.dev](https://docs.gettako.dev).
