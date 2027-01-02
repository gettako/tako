# Changelog

All notable changes to TAKO will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

Enhancements and modules such as the Fugu WAF addon may be added. Tako stays focused on deployment and fleet operations: no template catalog, no ads, and no unrelated super-app features.

### Added

- **Announcements with formatting.** The message of an announcement on a status page is now written in Markdown, with buttons for bold, italic, links, code and lists, and a preview. Visitors see it formatted on the page and in their email. Announcements from before stay as they are. It needs a new Tako Pro. With an older one, the field takes plain text and says so.
- **A password for a status page.** Set one in the editor of a page that is not for everybody. Visitors enter it once and stay signed in for 30 days. Before that they see nothing of the page, not even its name, and search engines are asked not to list it. Pages without a password stay open as before. It needs a new Tako Pro. (#721)
- **Behind Cloudflare.** A switch under **Settings → Overview** for sites that use the proxy of Cloudflare. Fugu then shows, limits and bans your visitors instead of Cloudflare, and the rate limit counts each of them. Tako writes the networks of Cloudflare into `traefik.yml` of every node and gives them to Fugu, which you had to do by hand before. Traefik restarts on one node after the other. Networks you wrote yourself stay, also when you turn it off. Nodes need the agent of this release for the rate limit. (#716)
- **Test the protection of a service.** **Test Protection** on the **Fugu** tab of a service sends three harmless sample attacks to it and says what Fugu did with each: blocked, caught or let in, and why. It says so when Standard lets SQL injection through on purpose, and when the domain does not lead to the node. The samples are in no list of requests, and no attack figure, report or ban counts them. Nodes need the agent of this release. (#722)
- **Shared bans.** With Tako Pro, an address that Fugu banned on two of your services is refused by all others that ban addresses, on every node, and **Lift Everywhere** opens it again. It is off until you turn it on under **Fugu WAF → Rules**, where you also list the addresses that are never shared, such as your office. It ends after 24 hours at the latest, and no data leaves your servers. Nodes need no new agent. (#723)
- **See what Block and Strict would refuse before you switch.** **Preview Block** on the **Fugu** tab lists the paths where a service in Monitor mode would have refused requests in the last 7 days, with the number of requests and addresses. **Preview Strict** lets a service on Block and Standard try Strict for 7 days: Standard goes on protecting it, no visitor waits, and the same list shows what Strict would have refused. Skip a wrong rule or switch right there. Trying Strict needs the Fugu of this release and the memory of Strict meanwhile. Nodes need no new agent. (#526)

### Changed

- **The Fugu tab of a service starts with the caught requests.** The mode, the detection, outages and bans moved into a dialog behind **Settings**, and your rules follow below the requests. **Test Protection** is a button beside it and shows its result only after a test.
- **Maintenance is planned in your own time.** The start and the end of planned maintenance are chosen from a calendar in the time zone of your browser, no longer typed in UTC. Visitors still read UTC, and the form shows both.

### Fixed

- **The release has its name everywhere.** On stable, the console showed `stable+5084795` for v0.10.0, and an arrow to v0.10.0 as if it were an update. The menu, **Settings**, the nodes and the messages of an update now say `v0.10.0`. The commit shows when you point at the version under **Settings → Overview**, and it is in the node report. Nightly still goes by commit.
- **The rate limit works behind a proxy.** It took all visitors behind a CDN or load balancer for one, also when `traefik.yml` trusted that proxy. It now counts the address that the trusted proxy names. Routes follow with the next deploy, or when you save the limit. (#716)
- **No request is lost when Fugu gets a new version.** A protected service answered `502` for about 4 seconds when a route of its node had changed in the minute before. At other times its requests passed unchecked. The new Fugu now starts beside the old one and takes over when it is ready. When it does not start, the old one goes on. Nodes need the agent of this release. (#728)

## [0.10.0] - 2027-01-02

### Added

- **Past outages on a status page.** A page of Tako Pro lists each outage of two minutes or more with its start and its length, without any work of yours. The list begins with the update and keeps 90 days. It needs a new Tako Pro. (#667)
- **A message when a service becomes slow.** Tako Pro tells your notification channels when a service on a status page answers at least three times slower than usual three times in a row, and when that is over. Turn it off under **Settings → Notifications**. It needs a new Tako Pro. (#667)
- **Choose which variables are secrets.** Each variable in **Key-value** has a **Secret** switch. It turns on by itself for a new one that looks like a secret, and an address with a password in it, such as a `DATABASE_URL`, now counts as one in **Raw .env** and **Paste .env** too. A stored variable becomes a secret without typing its value again. What is stored today stays as it is. (#664)
- **Alerts for cron jobs and memory.** Tako sends a message when a cron job begins to fail and when it works again, and when a service was ended at its memory limit, at most once an hour. Both are rules under **Settings → Notifications** and are on by default. (#663)
- **Invites by email.** With a mail server set, **Invite Member** emails the link to the person it is for, and **Pending Invite Links** can send it again. When the email does not go out, the dialog says why and you copy the link as before. The token now comes after a `#` in the link, which keeps it out of the access log. Links you already sent still work. (#665)
- **Uptime in the reports, and a year at a glance.** With Tako Pro, each report says how long every service was up and down, also in the PDF and by email, counted like on a status page. A project without Fugu can have one too. **Year** in the reports shows the last 12 months: a chart, the totals, and the uptime and the attacks of each service. **Download CSV** takes the months into a spreadsheet. Uptime is now kept for 13 months. It needs a newer Tako Pro than 0.2.0. (#662)
- **Your name and logo on everything a client sees.** With Tako Pro, set a main brand once under **Settings → Tako Pro**. It is on the PDF reports, their emails and every status page, and they no longer name Tako or Fugu. A status page can still have a name or a logo of its own, and falls back to the main brand without one. The name that your reports have today becomes the name of the main brand. It needs a new Tako Pro. (#666)

- **See what Tako Pro makes before you buy it.** Without a license, **Settings → Tako Pro** shows an example of a client report and of a public status page. Under the charts of **Fugu WAF → Requests**, one line tells an admin that Tako Pro can make a report of it. Close it and it stays away in that browser. Everything in **Requests** stays free.
- **The end of a Tako Pro trial comes with a warning.** In its last week, **Settings → Tako Pro** says in how many days it ends and what stops then. After the end of any license, the page counts what stopped: status pages, reports by email, and rules on countries and networks.

### Changed

- **Try Tako Pro first.** Without a license, **Start a Trial** is now the main button under **Settings → Tako Pro**. It is gone when Tako Pro knows that this installation had a license.
- **Settings of Tako Pro and of email are easier to find.** **Settings → Tako Pro** now has the license and your brand only. **Renew or Add Nodes** opens the order page with your license, the installation ID is in view, and how the server hears about renewals is one line with a dialog. The Monday summary and the message about slow services are now alert rules under **Settings → Notifications**, where the mail server has its own place at the top. (#678)
- **The console shows only what your Tako Pro can do.** Tako and Tako Pro are updated apart from each other. Tako Pro now lists its features, so a tab or a button no longer appears before it works. An older Tako Pro sends no list, and the console looks as before. (#668)
- **Reports and Status Pages have a group of their own in the menu.** What you show to clients is now under **Sharing**, below **Infrastructure**. Without Tako Pro the group is not there. The addresses are the same. (#710)
- **Menu names have a capital on every word.** **Status Pages**, **Audit Log** and **Live Traffic** are written like this in the menu, on their pages and in the search. (#710)
- **The disk card of a node is short again.** What Docker uses is behind the info button in the corner of **Disk Allocation**: a bar and the parts, largest first. The button turns into a warning when Docker could not be measured. (#712)
- **Titles, tabs and labels have a capital on every word.** **Service Settings**, **Disk Allocation** and **Last Run** are now written like the menu and the buttons. Sentences, values and the labels of form fields stay as they were. (#712)
- **Reports have their own place in the menu.** They were a tab of **Fugu WAF**, but they are about uptime too. Old links to the tab open the new page. (#662)
- **Fugu 0.2.1 and Tako Pro 0.3.0.** Stable installs these versions, each with the digest that was tested.

### Fixed

- **Backups of MariaDB work with its own variables.** A database set up with `MARIADB_ROOT_PASSWORD` and the like, as in the docs, could not be backed up or restored, because Tako read only the `MYSQL_` names. **Auto-detect** now also looks at the image, so it finds a Redis or Valkey without a password too. If you have such a database, run a backup once after the update. (#706)
- **The first notification channel turns alerts on.** On a new installation, **Global notification dispatch** was off, and a channel could not be filled in or tested before you found the switch. Saving the first channel now turns it on. Turn it off later and it stays off. (#689)
- **One rule for a new password.** It needs at least 10 characters of any kind, in the installer, an invite, your profile, the API and `tako user reset-password`. An invite took 8, and your profile also asked for a capital, a number and a symbol. Passwords you have today keep working. (#688)
- **A rollback no longer makes a secret readable.** Going back to a version from before a variable became a secret stored it in plain text again. The API also refuses an encrypted value, which it would have decrypted when read. (#664)
- **Uninstalling removes the images of a stable install too.** `install.sh --uninstall` only removed those of nightly. It now lists each image before it asks, also with `--dry-run`. (#687)
- **Uninstalling removes Tako Pro and the images of both addons.** The container of Tako Pro kept running after `install.sh --uninstall`. It goes now, its data only with `--purge`. The images of Fugu and Tako Pro go too. (#704)
- **Old volume backups are deleted from the node.** Without a bucket, only the entry in the list went, and the file stayed in `/opt/tako/data/agent/volume-backups`. Now the file goes first, and the entry stays as long as the file could not be deleted. Files left there by earlier versions are not in the list, so Tako does not touch them: delete those you no longer need by hand. Nodes need the agent of this release. (#685)
- **A volume backup waits for its node.** One that was due while the node was offline failed at once and was not made up for. It now runs once when the node is back, and does not count as failed until then. (#686)
- **A slow service behind Fugu no longer gets `504` after 60 seconds.** An export or a report may take as long to begin its answer as it does without Fugu. Nodes need the agent of this release. (#690)
- **A node stays usable after the master was down.** When the master came back after more than 15 seconds, it could drop the connection of a node that had just returned. The node looked online, but a deploy or an update said that its agent was not connected, sometimes until the agent was restarted. (#720)
- **The memory alert works for Compose services.** When a container of a Compose service was ended at its memory limit, Tako did not know which service it belonged to and stayed silent. This also holds for a container with its own `container_name`. (#719)
- **Database backups use the prefix of their plan.** The API took a `prefix` and ignored it, so each archive went to the root of the bucket. New archives now go to that folder, or to `services/<slug>/backups/` when the plan names none. Older ones stay where they are, and restore and retention still find them. (#727)
- **A stopped container is noticed after 30 seconds.** It took 90 before the service counted as down. So an outage of up to about three and a half minutes was missing in the list of a status page, sent no email to subscribers, and a longer one looked shorter than it was. (#726)

## [0.9.0] - 2027-01-01

This release installs Fugu 0.2.0 and Tako Pro 0.2.0.

### Added

- **Reports by email.** With Tako Pro, an admin can send the PDF each week or month, for all projects or one, to the addresses they enter under **Fugu WAF → Reports → Email Reports**. Nothing goes out until then, and the tab says why a report did not go. It needs Tako Pro 0.2.0. (#650)
- **Alerts by email.** Enter addresses and a mail server under **Settings → Notifications**. Alerts, recoveries and deploy results then arrive by email, with the retries of the other channels. The status pages of Tako Pro send through the same mail server, and one that was already set there is taken over. (#634)
- **Reports say what happened in words.** With Tako Pro, a report opens with a short summary, compared with the week or month before when there is a full one. It names the rules by what they look for, and lists the top countries, also in the PDF. The **Reports** tab shows the top addresses too, but the PDF never names one. It needs Tako Pro 0.2.0, which counts countries from its first day on. (#646)
- **See which services are attacked, and change several at once.** The **Services** tab of the Fugu WAF page counts the attacks of the last 24 hours on each service and says when the last one was. Three figures show how many services block, how many do not, and how many are on a node without Fugu. Click one to list only those. Choose several services to change their mode together. (#643)
- **See and install a new Fugu or Tako Pro on nightly.** Both can change without a new Tako. The **Fugu** tab of a node, the Fugu WAF page and **Settings → Tako Pro** now say so, and one button updates only that program. They also show which build runs. Nodes need the agent of this release. (#639)
- **Activate a Tako Pro license.** **Get a License** under **Settings → Tako Pro** opens the order page with the ID of your installation filled in, and **Start a Trial** the form for 14 free days. Paste the license in Tako. Tako then downloads Tako Pro and runs it beside the master. Everything that is free today stays free.
- **Deploy only by hand.** Choose **None** under **Service settings → General → Deploy triggers**, and a push or a tag no longer deploys the service. The repository stays connected. (#625)
- **Public status pages with Tako Pro.** Show your clients whether their site is up, on your own domain with your name and logo, with 90 days of history and how fast each service answers. Give each service the name your clients know and a short description, sort them, and put them in groups that start open or folded. A preview beside the form shows the page while you edit. Point at a day to see how long a service was down. The pages have their own place in the menu. Visitors can subscribe to an email when a service goes down or recovers. Announce a problem or planned maintenance above the services, and email it to the subscribers if you like. The status in the console stays free.
- **Deny countries and networks with Tako Pro.** A rule of Fugu WAF can refuse visitors by country or ASN, or let in only those you name, for one service. An address without a known country is never refused. Tako looks them up in its own databases, so nothing leaves your server. It needs Fugu 0.2.0.
- **Logs no longer fill the disk.** The containers of a Compose stack keep 150 MB of log each, like other services, and those of Tako 30 MB. A stack gets this with its next deploy, and `logging` in your file still decides. The page of a node shows how much the logs take, and warns at a tenth of the disk. (#622)
- **A bell with what is wrong now.** It sits beside your avatar and lists the alerts that are firing: a node that is offline, a backup that failed, a certificate that is not renewed. Each one leads to the place to fix it, and disappears when it is over. (#601)
- **A message when a domain stops pointing at its node.** Tako looks up the domains of your services every 5 minutes and tells you what the DNS says now, since when, and what to check, before the certificate fails to renew. It is a new rule under **Settings → Notifications**. (#587)
- **Private repositories on any Git server.** Enter the SSH address of a repository on GitLab, Bitbucket, Codeberg, Gitea or another server. The service gets a deploy key of its own, which you add there and can rotate. (#623)
- **Rules of your own in Fugu WAF.** Allow or deny requests by source IP, network, path, host, user agent and method, for one service or all, with AND, OR and "does not". The first rule that matches decides, before CrowdSec is asked. A rule can end by itself after 1 hour to 30 days, and Tako refuses one that would lock out you or a node. A rule that denies nothing, because the service is not in Block mode for example, says so. (#586) Drag a rule to change the order, or move it with the arrow keys, and filter the list by **Allow** or **Deny**. (#642)
- **See which services Fugu protects.** The **Services** tab of the Fugu WAF page lists the mode of every service and changes it. The **Rules** tab shows how many requests each rule matched and when the last one was. The counts need Fugu 0.2.0.
- **External services.** Send a domain to something that Tako does not run, such as a hosting panel or a machine in your network, with a certificate, passwords, rate limits and Fugu like any other service. Tako tells you when it stops answering. Only an admin can connect one, and the address cannot be the node itself or a Docker network on it. Nodes need the agent of this release, and Fugu 0.2.0 for an `https://` address. (#550)
- **What fills the disk of a node.** Its page splits the disk into images, containers, volumes and build cache, and offers a prune when that would free a quarter of the disk or more. Nodes need the agent of this release. (#616)
- **Choose what Tako Pro tells gettako.dev.** With a license it checks in once a day: it reports the nodes in use and the versions, and a renewal arrives without pasting, or at once with **Refresh License**. An admin can limit that to a look at the list of revoked licenses or turn it off, and can read what was sent. Tako without Tako Pro sends nothing.

### Changed

- **Nightly downloads finished images.** A node no longer builds Tako and Fugu itself, so an update takes less time, CPU and memory. An update appears once the tests of a commit passed and its images are ready, and a commit that changes only the docs is none. Nightly brings the newest Tako Pro too. The first update to this version still builds once.
- **What interrupts a service asks first.** Restart, Stop Service, cancelling a deploy, updating a node from the list, revoking a maintenance link and removing the CTI key no longer start with one click.
- **A release installs exactly one build of Fugu and Tako Pro**, named by its version and digest. (#538)
- **Ban This Address** in **Inspect** now adds a rule for all services. Earlier bans stay with their service until they end. (#586)
- **The addresses that a service never checked are a rule now.** Tako turns each list into a rule that allows it. (#586)
- **Buttons and icons follow one rule in the whole console.** The main action of a page, a dialog or a form is a full-size button, and the same action has the same icon everywhere. Corners are less round, and the border of a card under the pointer fits both themes.
- **Menus look and work the same everywhere.** Every header has the same **⋯** menu, with an icon for each action and what deletes something last and in red. It no longer repeats the buttons beside it. Tables show up to three actions as icons in the row.
- **Edit Node** changes the name and the place on the map in one dialog, from the list and from the page of a node. A new name leaves a place that was found automatically alone.
- **Prune Docker cache and Restart Traefik are in the menu of a node.** **Upgrade Traefik** is gone from there: **Update Tako → Traefik** in the settings does it for all nodes, one after the other.
- **A Compose service from Git has no Docker Compose tab** as long as its file is in the repository. **Service settings** has a link to write one in the console instead.
- **The only admin has no role to choose**, and an admin who becomes a member is asked first.
- **The audit log and the recent deployments have pages of 50.** **Your activity** in the profile can show all your entries, not only those among the latest 200 of everybody. The details of an entry are easier to read.
- **The names in the console are written one way.** Titles and labels start with one capital letter, as in "Service settings". Buttons and menu actions have one on every word, as in "Deploy Now". The text in menus is as large as on a button. The menu says **Audit log** and **Monitoring**, like the pages. The audit log says "Deploy service" instead of `deploy_service`, and its search finds both.
- **Rows of a table have icons for their actions, without a label or a border.** Services, backups, deployments, cron jobs and invites did not follow that. The name shows when you point at an icon. Every field has its label above it, at the same distance.
- **The head of a service shows its domain.** Open it or copy it there. Other domains are in the menu next to it.
- **The page of a node says how Fugu is doing**, next to the kernel, Docker and the agent.
- **The deployments of a service have columns for the commit and for who started them.** They were all in the first column.
- **Attack labels on the Fugu pages are shorter.** They say XSS, SQLi and RCE, and a CVE number links to its public record. (#582)
- **Inspect is easier to read.** A watermark says whether a request was banned, blocked or allowed, and the request, with the matched parts marked, is apart from the reason. It names the country and network of the address, looked up in databases inside Tako. The list and the chart use the same colors. (#584)
- **The Fugu WAF page shows the top source countries**, with their events and addresses. Choose one to list only its requests. (#585)
- **The Fugu WAF page is tidier and live.** New requests appear by themselves, 50 on a page. The search and the filters, now also by country, are right above the list. How long requests are kept and the CTI key are under **Settings**. Its head and tabs stay in place when you change the tab.
- **Click an address to see who it is.** Its country, network and history on your services open in place, from the list and from Inspect. With your own CrowdSec CTI key it also shows what others reported. (#583)
- **Shorter maintenance links.** They end in `/.tako/bypass#` and a token of 22 characters, of which Tako keeps only the hash. Links made before the update keep working until they expire. Nodes need the agent of this release for new links. (#597)
- **`compose.yaml` is the name of Compose files, as Docker recommends.** A new installation has `/opt/tako/compose.yaml`; one that has `docker-compose.yml` keeps it. In a repository, Tako now looks for `compose.yaml` first and for `docker-compose.yml` last, like Docker. It was the other way round, so a repository that has both now deploys the other file. Set **Compose file path** to choose one. (#590)
- **A node without Traefik shows only what works on it.** The Traefik and Fugu tabs, **Restart Traefik** and the rate limit of its services are gone. The page of the node says what does not work there, which container or program holds ports 80 and 443, and the command that adds Traefik. Fugu cannot be turned on for a service there, and a service that had it on says that it is not active. (#612)

### Fixed

- **Settings → Notifications scrolled past its end and took the sidebar with it.** The window itself could scroll below the page. The attack list of Fugu WAF and the deployments of a service did the same on a phone. Now only the page scrolls.
- **A busy service behind Fugu could answer `502`.** Traefik opened a new connection to Fugu for most requests and ran out of ports at a high rate. It now keeps up to 200 of them open. Nodes need the agent of this release. (#635)
- **A flood could send attacks around Fugu.** Traefik gave its health check 500 ms. With 1,000 requests at once on a small node Fugu answered later, so Traefik took it for down and sent requests straight to the service, or answered `502` within a minute of a deploy. It now waits 10 seconds for the check and 5 for a connection. Nodes need the agent of this release. (gettako/fugu#3)
- **A banned address could get through for a few seconds after a node restarted.** Traefik can answer before Fugu runs, and then sent requests straight to the service. It now waits for Fugu, for a minute at most, and answers `502` until then. (#547)
- **A maintenance link could answer "no available server".** Traefik's health check followed a redirect of the application to its public address, met the maintenance page there and took the service for down. (#597)
- **A password was enough when the two-factor setting could not be read.** The sign-in now stops with an error instead of skipping the code. (#608)
- **A container that crashed during the health check was reported as unhealthy or as a network problem.** The deployment log now says that the container exited and how often it restarted. One that restarts a few times until its database answers can still pass the check. Nodes need the agent of this release. (#624)
- **A service without a health check path went live although its container crashed at once.** The deploy now fails when the container keeps restarting, and the running version stays online. One that restarts a few times and then stays up for 10 seconds still passes. Nodes need the agent of this release. (#632)
- **The terminal of an image without a shell showed an error of the container runtime.** It now says that the image has no shell. Nodes need the agent of this release. (#656)

## [0.8.0] - 2026-12-30

### Added

- **Rotate the internal CA from Nodes.** Updated agents reconnect with new certificates. Tako shows which nodes are still waiting before the old CA can be retired. (#545)
- **Preview a service in maintenance.** An admin can open its HTTPS domain with a six-hour link or revoke the link early. Domain passwords and Fugu still apply. Deploy remains the primary service action, with Stop separated from the other buttons. (#557)
- **Encrypt cluster snapshots on disk and in S3.** Under **Settings → Backups & Snapshots**, save the private key outside the cluster before turning on encryption. New scheduled snapshots use the saved public recipient. Keep the private key to restore its snapshots. (#544)
- **See published ports on Compose services from Git.** Protection settings name the TCP ports the node reports as published outside loopback for explicit and automatically routed domain targets. (#541)
- **Check for shared visitor addresses before turning on bans or rate limits.** The console compares domain DNS with the node and shows when Fugu or Traefik recorded a matching visitor address. (#541)
- **A node can have a name of its own.** **Rename** in the actions of a node sets the name the console shows instead of the hostname. The hostname stays under the name. An empty name gives the hostname back. Nothing else changes: the node keeps its id, certificate and services. (#400)
- **Validate in the Compose and Traefik editors.** It names the first mistake in the YAML and its line, without saving. A save that fails shows the same message in the same place, and a Compose file with a mistake now names its line too. (#481)
- **Turn the Traefik access log off.** **Settings → Overview → Traefik access log** turns it on or off on every node. It changes only the `accessLog` key of `traefik.yml` and restarts Traefik one node after the other, after a warning; a node that is offline gets it when it connects. With the log off, the Live page says so. A cluster where nobody chose keeps the log it has. (#393)
- **`traefik.yml` of a worker can be changed in the console**, like the master's, and **Restart Traefik** applies it. The restart checks that Traefik keeps running and shows what Traefik said when it does not. The editor warns that a mistake in `traefik.yml` takes the sites of the node offline. Workers need the agent of this release.
- **A heartbeat for when the master is down.** Alerts run on the master, so it could not report its own failure. **Settings → Notifications → Heartbeat URL** is called every minute while alerts work, and a monitoring service outside the cluster warns you when the calls stop. (#542)
- **A warning when a protected service can be reached around its protection.** The settings of Fugu, the rate limit and the password of a domain name the published ports that reach the service without Traefik, also before you save. (#541)
- **Fugu says what is wrong and since when.** A node showed only that Fugu runs or has a problem. It now tells Degraded, CrowdSec down and Fugu down apart, also in the list of nodes, and a service says whether its requests are not checked or refused meanwhile. An outage that was over before you looked shows as Degraded for 5 minutes. (#532)
- **Choose how long caught requests are kept, and delete all about one visitor.** The number of days is now set below the list of caught requests, without a restart. **Inspect** can delete everything from an address: the caught requests of all services and the alerts CrowdSec keeps on the nodes. Nodes need the agent of this release for the second part. (#548)
- **Why a certificate is missing or late, and Try again.** The overview of a service says in plain words why Let's Encrypt gave none, with Traefik's own message. **Try again** asks once more without waiting for the next deployment. The alert about a certificate close to expiry names the reason too. Needs the new agent. (#543)
- **Skip a rule for one field.** **Not an attack** at a caught request fills in the narrowest exception: the rule, the path and the field that matched, such as the text of an editor. The rule keeps protecting everything else there. Needs the new Fugu, which nodes get with the update. (#527)
- **Lift a ban, and ban an address yourself.** The list of banned addresses in the **Fugu** tab of a service has a **Lift** button. **Inspect** can ban the address of a caught request for 1 hour to 30 days. Needs the new Fugu, which nodes get with the update. (#525)
- **How much Fugu slows a service down.** The **Fugu** tab of a service shows how long half and 95% of the checks of the last hour took, those of requests that passed included. Needs the new Fugu, which nodes get with the update. (#531)
- **Bans hold when Fugu restarts or is updated.** They were kept in memory only, so an update during an attack let everybody back in. (#547)
- **A Compose service lists the volumes its containers really mount**, with their size and place, on its overview. A stack that starts on another volume than you expect is visible there, not only in the deployment log. Nodes need the agent of this release. (#358)
- **A deployment does not start on a node without room for it.** Before it builds or downloads anything, the agent checks that 1 GB of disk and 100 MB of memory are free, swap included. The message says how much is free and how much is needed, and the version that runs is left alone. **Deploy limits** in the actions of a node changes both numbers, and 0 turns a check off. Rollbacks and changes of the number of replicas always start. Nodes need the agent of this release. (#412)
- **A report about a node to paste into an issue.** **Diagnostics** in the actions of a node collects the versions, the connection of the agent, disk, memory, Docker, the containers of Tako, certificates, and whether the node reaches the registries and GitHub. It has no environment variables, secrets or logs, and changes nothing on the node. A node that is offline gets a report too. Nodes need the agent of this release. (#413)
- **Alerts and deployment results to any URL.** A new webhook channel posts JSON, signed when you set a secret, with the same retries and test button as the other channels. (#542)
- **Restore a database backup from the console.** The backup settings of a service list its backups. **Restore** loads one into the same service, after naming the database it overwrites, or into a new copy of the service. A backup that is damaged or of another engine is refused before anything is written, and a failed restore says what state the data is in. Nodes need the new agent. (#546)

### Changed

- **The service page is decluttered.** Deploy and Restart stay in the header; Maintenance and Stop move into the header menu, Stop last and marked destructive. Tabs that do not apply to a service kind are hidden, related settings share a section, and the tab order follows how often each is opened. (#591)
- **CA rotation lives in the Nodes menu.** It is a rare, consequential action, so it no longer sits next to the daily node actions. (#580)
- **Toggling the Traefik access log shows a restart, not a failure.** While Traefik restarts to apply the change, the console shows the node as restarting and recovers on its own, instead of reporting it not reachable. (#579)
- **The console wears the new slate and rust logo**, with matching colors, consistent dialog, badge and phone layouts, and consistent corner radii on the avatar menu and the danger panel. (#581)
- **The documentation was rewritten** to cover every feature of the console, with measured resource usage for Tako alone and with Fugu in its Standard and Strict profiles, the v1 compatibility policy, and CrowdSec attribution on the Fugu page. The Fugu profile descriptions now say plainly what Standard does not stop and what Strict refuses. (#574)

### Fixed

- **A Compose service created through the API with the type `docker_compose` deploys its Compose file.** The API reference named that type, but the server did not know it: it built the `Dockerfile` of the repository, or read it as the Compose file and failed. Services that were created this way work from their next deploy. The reference now lists the types the server knows. (#551)
- **A failed health probe shows as an error**, not as a neutral state.

## [0.7.0] - 2026-12-28

### Fixed

- **An image without a shell, `wget` or `curl` can be deployed.** Tako ran its health check inside the container with these tools, so images such as `traefik/whoami`, distroless ones and many `-slim` ones never passed it, however healthy the app was. The agent now makes the check over the network for them, during the deployment. Nodes need the new agent for this. (#510)
- **The guides say how to let another server join.** A new master accepts agents only from itself, and nothing but the end of the install output said so. `install.sh --expose-grpc` now opens the port on a master that is already installed, without installing it again, and a worker that cannot reach the master stops with the command to run there. Installing a master again keeps the port as it was. The security guide says how to limit the port to your nodes, and that UFW does not block it. (#511)
- The page of a node shows the CPU and memory of Fugu a few seconds after it started, instead of "Unknown" for up to 30 seconds.
- **A compose file stored in Tako finds the files of its repository.** For a Compose service with a repository that has no compose file, `build: .` and `./file` started in a folder without the source, so the build did not find the Dockerfile. They now start in the root of the repository. The next deploy moves what the stack wrote to a relative folder there, and stops the stack for that. A stored file that worked around this with `./src/...` has to drop the `src/`. (#499)
- **A deployment that fails before it touches the running version no longer marks the service as error.** With a missing env file, a failed build or an image that could not be pulled, the old version kept answering while the console showed error, and it stayed that way when the automatic rollback failed too. Now only the deployment is shown as failed. The log no longer blames a health check that never ran. Nodes need the new agent for this. (#498)
- The menu of the settings on a phone, and small selects in dark mode, have the same thin line as the cards and search fields around them.
- **Data of a Compose service in a relative folder is no longer lost when the server restarts.** With `./data:/data` in the Compose file, the data was stored in `/tmp/tako-compose` on the node, which the system empties at a restart. It is now kept in `/opt/tako/data/agent/compose`. **After the update, deploy every Compose service that uses a path starting with `./` once, before the server restarts:** that deploy moves the data, and stops the service while it copies. Going back to v0.6.5 or older after that starts such a service without its data. Named volumes were never affected. (#493)
- **A Compose file can mount files from its repository.** `./app.conf:/etc/app.conf` failed with "not a directory", or mounted an empty folder without a warning. (#493)
- **`env_file: .env` in a Compose file works.** It gets the environment variables of the service, also in a rollback. Before, the deploy stopped with "env file not found", and so did the automatic rollback. For another env file that is missing, the log says what to do. (#493)
- Deleting a Compose service keeps the files it wrote next to its Compose file, as it keeps volumes. (#493)
- **Logs no longer show color codes such as `[0m[91m`.** Deployment logs are stored as plain text, and the console also cleans up older deployments and the logs of a service. (#496)
- **GitHub gets a plain address to bring you back to Tako.** After installing the GitHub App on an account, GitHub could stop on its own error page although the install worked, also with a new app. The address Tako gave for the return already had a parameter that GitHub adds itself; it is now only `/settings`, and the Git tab opens by itself. An app you already have needs the new **Setup URL** once, as GitHub does not let Tako change it: **Settings → Git Providers** shows it with a link. Not yet tested with a real app on GitHub. (#399)
- **A worker that lost its certificate or its state can be brought back.** The install command was refused because the worker's own Traefik uses ports 80 and 443, and with a token from **Connect node** the machine came back as a new node: its services kept running but could no longer be deployed or moved. **Enroll again** in the actions of an offline worker now gives a command that brings back the same node with its services. If a worker already came back twice, the guide says how to put that right. (#489)
- The page of a node shows that it went offline or came back without reloading the page. (#489)
- **The Live map shows every node when several are in the same place.** Nodes of one country without a city of their own covered each other, so five nodes looked like two. They are now next to each other; their saved location does not change.

### Added

- **A rate limit for each service.** Set how many requests per second one address may send, and how many at once, under **Service Settings → Domains & Routing**. What goes over it gets a 429 page, or JSON. It is off at first, applies without a redeploy and needs the new agent on the node.
- **Fugu, an optional web application firewall, as an experiment.** Install it on a node in its new **Fugu** tab, then turn it on for each service: Monitor lists what it would stop, Block stops it. The rules come from CrowdSec, which is installed with it. The **Fugu WAF** page has a chart of the caught requests per hour and lists those of all services with the kind of attack, repeats as one row, without passwords and tokens, **Inspect** shows the full address, the rules, what was tried and how long the check took, a rule that is wrong can be skipped for one path, the node shows what Fugu and CrowdSec used in the last 24 hours, a shield in the list of nodes shows where Fugu runs, the **Live** page marks attacks in the log and in red on the map, and an alert says when a node is not protected. For now it can only be installed on the nightly channel, where each node builds it from its [source](https://github.com/gettako/fugu) and again with every update of Tako. Nodes need the new agent. See the [documentation](https://docs.gettako.dev/fugu) and its limitations.
- **Tako Pro**, an extra license that today gives the advanced features of Fugu: reports, a review of false alarms and messages about attacks. Tako stays completely free, and protection does not depend on the license. Its place is **Settings**, **Tako Pro**. It cannot be bought yet, but an admin can ask for a 14-day trial by email there.

### Changed

- The **Deployments** page can load older deployments. It ended at the latest 50.
- **All pages for visitors have one look, and there are more of them.** A domain nobody uses, the first deployment, maintenance and a cancelled password now have a page, next to the two there were. They fit phones, follow the light or dark theme and load nothing. Programs that ask for JSON get JSON. The setting that hides the name Tako covers them all, and those of Fugu. Nodes need the new agent.
- Fields and selects have the same thin line as the cards and buttons around them.

## [0.6.5] - 2026-12-26

### Changed

- **The console has a new look, made for the new logo.** One background, white in light and dark blue in dark, thin lines, calmer pages and Phosphor icons. Light and dark still follow your system or the button in the header. Not tested on a live cluster yet. (#406, #483, #485)
- **The dashboard lists the setup steps that are left**, read from the state of the cluster, with a button for the next one. You can hide it. Below it are up to four nodes, the recent activity and one line about backups. (#406)
- **The access log on the Live page is under the map**, over the full width. Its height can be changed, and the filters, the export and **Clear log** are in menus. (#406)
- Heartbeats on the Live map and in the topology of nodes all travel at one slower speed, so a nearer node arrives first. (#406)
- The page of a service shows its health as boxes per hour and per day with details on hover, and CPU, memory and network side by side. (#406)
- Deployments and the audit log show a title and one line of details per row, with one search field and one status filter. (#406)
- **Update Tako** keeps the channel and the nodes under **Options**, and a running update lists only the nodes that need a look. (#406)
- **Settings → Git** shows one line per GitHub account. **Connect Provider** and **Disconnect GitHub App** are in the menu at the top. (#406)
- The cards and the table of nodes are calmer. **Update node**, **Edit location** and **Remove node** are in one menu on a card and are buttons in a table row, for admins only; an outdated or offline agent still shows without opening it. The dashboard shows the state of an agent only when it is outdated or offline.
- **Edit project** and **Delete project** are in one menu on the cards, in the table of projects and on the page of a project. **Delete service** is in a menu there too. A click anywhere on a card opens the project.
- **Settings → Overview** shows the state of the cluster in one box, now with the time of the last snapshot, instead of two lists of the settings sections. Only real problems are marked: a cluster without private registries, S3 buckets or notifications no longer says it needs attention.
- Focus and errors change the color of a border instead of adding a thick ring, and the headers of all dialogs look the same.
- The sign-in page shows a dotted map beside the form, with Indonesia lit and a slow ripple around it. It is a drawing and shows nothing about the cluster.
- On the profile page, a click on the picture changes it. The internal ID of the account is gone.
- **Update Tako → Traefik** lists the Traefik version of each node, updates only the nodes behind, one at a time with the master last, and shows how each one went. It said that every node restarts and closed without knowing whether anything had changed. Not tested on a live cluster yet. (#478)
- **Fields, selects and buttons have the same heights everywhere**, also on the sign-in page. Every section of a service and of **Settings** has the same header with its button on the right, and **Add Domain** is there too. (#479)
- The border of search fields, and of the filters in the audit log, is as light as the lines around it. (#486)
- **The console is easier to use on a phone and a tablet.** Filters stand in one row, on a phone behind one **Filter** button that counts the active ones. Tables no longer scroll sideways: less important columns are hidden on small screens. A recent deployment takes two lines, and the log of a deployment uses the full width. On a phone, **Restart**, **Stop Service** and **Start Maintenance** are in the menu beside **Deploy Now**, and the sections of **Settings** are one list. Not tested on a live cluster yet. (#487)
- Buttons have two heights instead of many, larger on a phone. Forms close with the X alone; **Cancel** stays where you confirm something risky. On the page of a project, a status filter with counts replaces the health line. (#487)

### Fixed

- **Members can no longer reach the files of a node.** A member could mount any folder of a node into a service, or use a Compose stack for it, and so act as root on that node. Compose stacks and mounts of node folders are now for admins only, also through the API, and so is changing what runs in a service that has them. Services that members made this way keep running: check the bind mounts of services you did not create yourself. (#416)
- **The access log no longer contains sign-in tokens.** Opening a terminal put the token of the session in the address, where Traefik and the server log it, so anyone who could read those logs could take over the session. The terminal now opens with a code that works once, within 30 seconds. The console no longer keeps the token where scripts on the page can read it. If the console asks you to sign in again after the update, that is expected. Scripts that call the API with `?token=` must send an `Authorization` header instead. To make tokens in old logs useless, sign out your other sessions. (#417)
- **Tako refuses to start with a secret that everyone knows.** Without `TAKO_AUTH_SECRET` a manual Compose install encrypted its passwords and keys with a value from the public source code. It now stops with a message until you set your own. What was saved before stays readable, but treat those passwords and keys as known to others and replace them. Installs made with `install.sh` already have their own secret. Not tested on a live cluster yet. (#418)
- **Another site on a neighbouring subdomain can no longer act with your session**, and other origins can no longer call the API from a browser by default. If you run a console or a tool on another address, list it in `TAKO_CORS_ORIGINS`. (#418)
- A path of a domain with a line break or a quote is refused. It could change the routing of other services. (#418)
- The server refuses requests that are too large, 4 MB for the API and 25 MB for a webhook, and a webhook without a signature before reading it. Anyone could fill its memory. (#418)
- A code of two-factor sign-in works once. A code that someone saw could be used again for up to a minute and a half. (#418)
- **The images run on supported versions again.** Server and agent used an Alpine release that no longer gets security fixes. Everything Tako is built from is now on its latest stable version and pinned to it. Tako itself uses none of the affected parts of the Docker library, but one of the reported holes (CVE-2026-92543) is in Docker on your servers: update every node to Docker Engine 29.8.2 or later. (#419)
- **Maintenance shows as maintenance and can be ended.** The console called such a service stopped, and **Start** then called it healthy while visitors still got the maintenance page; only the API could end it. The page of a service now has **Start Maintenance** and **End Maintenance**. (#420)
- **SSL active** now means that browsers accept the certificate. An expired or self-signed one, or one for another name, was called active too. The domain settings now give the real issuer and expiry, or the reason it is rejected. (#421)
- **The charts of a service show the last 15 minutes**, which is all that Tako keeps. The choices up to 24 hours drew the same few minutes, so a "peak of 24 hours" was wrong. The API refuses other ranges for a service. The charts of nodes keep theirs. (#422)
- A backup started through the API with a plan that does not exist is refused. It backed up by the first plan instead, which could be another database. (#423)
- **The audit log shows and searches everything.** The page searched only the latest 200 entries. Search and filters now cover the whole log, **Show older entries** goes further back, and the export holds every match. (#424)
- **Lists of deployments stay short.** They sent the full build log of every deployment, which made pages slow. The API now gives the latest 10 without logs. A script that needs more asks with `limit`, up to 200, and `offset`. (#425)
- **The Traefik editor keeps your edits.** **Refresh** did not load a file again, and opening another file dropped what you typed. It now asks before leaving, and warns before replacing a file that changed on the node. On the master it also showed an old copy of a file changed there, and said it saved when it could not write. (#426)
- The deployments page says when it is loading or failed to load. It claimed that there were no deployments. (#427)
- The console no longer asks the server for everything every few seconds. It follows the events of the cluster, and a tab in the background waits. (#428)
- The time zone in the settings is gone, because nothing used it. Times are in the zone of your browser. (#429)
- The access log on the Live page arrives as a stream, and requests to the console itself no longer count as visitors. (#414)
- **There is no default admin password any more.** A manual install without `TAKO_INITIAL_ADMIN_PASSWORD` started with a password that is in the public source code. A new cluster now refuses to start until you set your own. For existing clusters, see #464 below. A user added without a password got `password123`; that is refused now, so change it for anyone who still has it. Not tested on a live cluster yet. (#440)
- **An open session is no longer enough to take over an account.** Adding a passkey or changing two-factor sign-in now asks for the password. Wrong tries lock it for 15 minutes. An invite works once and cannot change an account that exists. An open terminal closes within seconds after its session ends or its user loses the right to it. Members can no longer remove the password of a domain by removing the domain. (#440, #441, #443, #444, #449)
- **A node stays connected when the renewal of its certificate gets lost.** If the answer did not arrive, the node was locked out until someone connected it again. (#438)
- **A token for a node adds only a worker.** Someone with such a token could add their server as a leader. (#448)
- **The installer keeps secrets in a file only root can read.** They were also in `docker-compose.yml`, which every user of the server can read. Run the installer again to take them out of there. Not tested on a live cluster yet. (#439)
- **Restoring a snapshot keeps what is secret now.** It brought used node tokens back to life, and deleted the current credentials, two-factor sign-in and passkeys. Those now stay as they are, and the dialog says what comes back. Not tested on a live cluster yet. (#436)
- **A restore checks the snapshot.** It said that the checksum was verified without looking. A changed file is now refused before anything happens, and the message says when there was nothing to compare with. (#437)
- **Restoring a volume waits for deployments and reports failures.** A deployment could start in the middle of it, and a service that did not stop was restored anyway. A service that was stopped now stays stopped. (#442)
- **Tako does not update without its snapshot.** When the snapshot before an update failed, the update went on and there was nothing to go back to. (#445)
- **A backup never lands in another bucket.** When its S3 bucket was removed from the settings, Tako used the default one, also to delete. It is an error now. A volume backup whose copy cannot be deleted stays in the list. (#446)
- Removing the GitHub App from one account no longer empties the repositories of the others. Their private repositories could not be deployed, and a push deployed where auto-deploy was off. Not tested on a live cluster yet. (#447)
- **A member cannot use the volume of another service.** A member could name it in a service of their own and read or change its data. Only an admin can do that now. (#461)
- **Members can no longer get around their role** in three more places. The repository of a service could be a folder on the node, a private registry could be added or removed, and a cron job of one service could be changed through another. (#458, #459, #460)
- **Restoring a snapshot keeps the nodes of the cluster.** Nodes that joined or renewed their certificate after the snapshot were locked out. They stay connected now. On a new master the nodes of the snapshot come back as before. Not tested on a live cluster yet. (#462)
- **Restoring a snapshot brings everything back.** Profile pictures, service logos, the health history and the state of certificates were lost. Not tested on a live cluster yet. (#463)
- **The old default passwords no longer sign in.** Clusters made by an earlier version could still have an account with `admin123456` or `password123`, which anyone can read in the source code. If yours has one, set a new password on the master with `tako user reset-password <email>`, best before you update. (#464)
- **Changing the email of an account asks for the password**, and for a code while two-factor sign-in is on. The other sessions of that account are signed out. A script that changes an email has to send `password`. (#465)
- **A service cannot start while its volume is being restored.** **Start**, **Stop** and **Restart** are refused until the restore ends, with the reason. The service could write into half-restored data. (#466)
- **An update makes `docker-compose.yml` readable for root only right away.** On older installs that only came with the update after it. The secrets stay in the file until you run the installer again. (#467)
- **A cron job that never ran is shown as failed.** While a node was not connected, its runs were recorded as successful. Not tested on a live cluster yet. (#468)
- **Apps without a Dockerfile are built on current versions**: Node 26 and Go 1.27 instead of Node 20 and Go 1.24, from their next deploy on. Add your own Dockerfile if an app needs an older one. (#469)
- **The last admin stays an admin.** A cluster with one admin could change that admin to a member or remove them, and then nobody could manage it. Tako now refuses until someone else is an admin.
- **Connect node** asks for a token once. When the token could not be made, the dialog asked again without end and flickered. Members no longer see the button, because only admins can add a node.
- The profile page keeps its open tab after a reload, and Back and Forward follow it.
- Borders in a dialog are sharp again. Depending on its height a dialog could stop on half a pixel, and every border in it looked thick, most often under _Container Image_ when creating a service.
- **Every delete asks first.** The trash button of a service on the project page deleted the service at once; it now asks for the name, like the service settings. Domains, ports, backup plans, invites, uploaded logos, profile images and node locations ask too. Questions and errors no longer open in a dialog of the browser.
- A project shows a green check only when all its services are healthy. It was green for 1 of 4 too.
- **Redeploying a service with a bind mount or volume works when it locks its files.** The new container started while the old one still held them, so the redeploy could fail, and the rollback after it too. Tako now stops the old container first, as it already did for databases, and starts it again if the new one fails. Such a service is down for the moment between the two. Read-only mounts do not count. (#408)
- **A failed deploy no longer takes the host ports of a service.** The deploy took them from the running container and never gave them back, so after a failed rollback the service could run without its ports, with only its web page answering. (#408)
- A rollback to an old deployment keeps the port and initial delay of the health check when that deployment did not record them, and never leaves a service with only some of its environment variables. (#408)
- **A Traefik file with broken YAML is no longer saved.** The editor said it was saved, and Traefik then could not read the file. It is refused now, with the line of the mistake, and the file on the node stays as it was. A dynamic file with Go templates (`{{`) is saved without this check. Not tested on a live cluster yet. (#480)

## [0.6.4] - 2026-12-24

Creating a service no longer deploys it, and the Compose templates are gone. Database backups run on their schedule, databases show addresses that work, and git submodules are fetched. The images are smaller too. No new features.

**Before you update**

- Take a snapshot. This release adds two database migrations.
- **Creating a service no longer deploys it.** Click **Deploy Now** on its page. A push deploys it only after that. Services that already ran keep working as before. (#397)
- A service created earlier that never had a deployment changes from Stopped to Not deployed, and waits for its first deploy too. (#397)
- **Database backup plans start to run.** The console created them as enabled, daily at 02:00 UTC, with 14 days of retention, but nothing ran them. Turn off the ones you do not want. (#382)
- Update the agent on every node, then deploy each database once. It gets the address for other services with that deploy. (#383)
- A repository with a submodule Tako cannot read fails to deploy, even if the build does not need it. Set `update = none` for it in `.gitmodules`. (#381)
- Scripts that run `docker` inside the agent container stop working. Use the `docker` of the host. (#375)

**Not tested yet**

- Creating a GitHub App, installing it and changing an installation with a real GitHub App (#399). The manifest, the older-app note and the connected installations were checked on a live cluster; the full flow needs a test account or organization.
- The create modal and the Not Deployed screens at phone width (#396, #397). Light and dark desktop passed on a live cluster.
- Whether the smaller metrics table stays at its new size over 24 hours (#375). The thinning itself passed on a live cluster.
- A reboot of the host with the smaller agent image.
- The new installer on a server with a real domain and a Let's Encrypt certificate. It was tested in a fresh Ubuntu 24.04 container.

### Changed

- **Creating a service asks only for its type, source, name and node.** It opens on its own page as Not deployed, without a container or a route. Set its variables, ports, volumes, domains and limits there, then deploy it. (#397)
- **A push or a tag does not deploy a service before its first deploy.** The node can still be changed until then. (#397)
- **New services no longer get port 8080, `PORT`, `NODE_ENV` and a 1024 MB limit filled in.** They use port 80 and 512 MB until you change that. The port is under **Networking & Ports**, and the API accepts `ports` on an update. (#397)
- Metrics of nodes are kept in full for 6 hours, then as one average per minute for 7 days. Short peaks are less sharp in the 24-hour graph of a node. (#375)
- **A deploy of a database stops the old container before it starts the new one.** The database is down for some seconds. If the new one fails, the old one starts again. (#383)
- **Creating a database of an unknown type without an image is refused.** The API answers 400 and names the supported types. Before, `mariadb` was accepted and failed to deploy. (#390)
- A failed health check shows the last output of the container. (#387)
- In the API, `connectionString` is the address from the node, and `internalConnectionString` the one for other services on it. Either is left out when it would not connect. (#383)
- **After an install, you open the console through an SSH tunnel or a domain.** The installer prints `http://localhost:3000` with the `ssh -L` command to run on your computer, and where to set a domain. By default the console still listens only on the master itself, and the bare IP still answers 404. (#374)
- **Running the installer again on a master keeps the route of the console domain.** It used to overwrite it. (#374)
- **The tab and the settings section of a service are part of its address.** Reload, shared links, Back and Forward keep them. Before, every reload went back to the overview. (#372)
- **Pruning, updating and restarting on the page of a node ask first.** Update agent can only be chosen when there is an update. Actions that only admins may use are hidden from others. (#394)
- The header of the Live page is one line. It showed the node status twice and had two pause and two full screen buttons. (#394)
- The console shows the free disk space of a node and of the cluster, and the running version at the foot of the navigation. (#394)
- The terminal of a service shows user, host and folder in color. Update the agent on the node to get it. (#394)
- The agent and console images are smaller: 99 MB instead of 128, and 166 MB instead of 212, unpacked on amd64. The agent image no longer has the `docker` command in it. (#375)

### Removed

- **The Compose templates**, "Web App + Redis Cache" and "REST API + PostgreSQL". A Compose stack comes from GitHub or a public Git URL. Services made from a template keep running. (#396)

### Fixed

- **Domains of a Compose stack from a repository reach the right container.** Tako sent them to `tako-app-<service>`, which no container is called, and they answered 502 unless you added that name to the compose file. **Add Domain** now offers the running services of the stack and every port they expose. A domain without a chosen container goes to the only service that declares its port, or the App Port when none was chosen; the deploy log says when there is no such service. Update the server and the agents, then deploy the stack again. Like other Compose stacks, these ignore the path of a domain. (#401)
- **A worker that recycles itself is no longer shown as a crash loop.** The console warned "restarted 160 times" about a container that exits cleanly every hour. It now warns about a crash loop when the health history does, and about single exits with an error or out of memory, without the lifetime count. (#402)
- **Connecting GitHub needs no setting on GitHub.** After Tako creates the app, the same tab goes on to its install page. It used to open a new tab, which browsers block. Installing the app and changing an installation both return to Tako, also when you open the console over plain HTTP. (#399)
- **An older GitHub App may need one checkbox, once.** Apps created before v0.2.0, or over plain HTTP before this release, can leave you on an error page of GitHub after you change an installation. **Settings → Git** now links to the settings of the app and says what to select: **Redirect on update** under **Post installation**. GitHub does not let Tako change it. Dismiss the note if your app already returns to Tako. (#399)
- A GitHub App installation that Tako could not sync shows up as a failed delivery on GitHub, with the reason, and can be sent again. Tako used to answer that all was well. (#399)
- **A redeploy of a database keeps every volume.** Volumes that the image declares for itself, such as `/data/configdb` of MongoDB, were replaced by empty ones. The volume with the data was never affected. (#395)
- **The metrics of nodes no longer fill the database.** The table grew by about 10 MB a day on four nodes. The file does not get smaller by itself, but the freed space is used again. (#375)
- **Database backup plans run on their schedule.** Old archives are deleted after the retention time, except the newest one, and failed or late backups send an alert. (#382)
- **A database backup without the database in it is a failure.** PostgreSQL could be skipped, MySQL dumps had warnings mixed in and could not be restored, and Redis dumps never worked. (#382)
- **A redeploy no longer runs two database servers on the same data.** The old container kept running next to the new one, which can corrupt the data. (#383)
- **PostgreSQL without a version deploys.** Since version 18 it keeps its data in another folder. Data of an older major version is not upgraded: that deploy fails and the old version keeps running. (#387)
- **Databases such as pgvector and TimescaleDB keep their data.** With an image name Tako did not know, every deploy started an empty database, or failed its health check. The next deploy uses the data of the running container. (#388)
- **The connection string of a database works.** It showed the public IP of the node, where nothing listens. (#383)
- **Usage bars and the steps of a deployment can be seen in dark mode.** They had the color of the page. (#394)
- **Hiding the log on the Live page no longer freezes the map.** The full-screen map stopped the requests that the map and the figures are read from. (#394)
- The page of a service says when it has no CPU or memory limit, and shows the memory limit of a Compose stack. The line was empty. (#394)
- **Git submodules are fetched.** One that cannot be fetched fails the deploy with the reason. (#381)
- **The installer no longer prints an address that answers 404.** It printed `http://<server-ip>`. (#374)
- **Running the installer again no longer opens the console on every host.** The route it wrote also answered on the bare IP, over plain HTTP, until the server restarted. (#374)

## [0.6.3] - 2026-12-23

Cleanup release: it fixes the low-priority bugs of the audit. No new features and no database migration.

With it, no bug of the audit is left open: critical, high, medium and low are all closed. Many fixes were also checked on a live cluster; the rest rely on automated tests. The remaining feature requests wait until after 1.0.

**Before you update**

- Update the server and the console together. With an older server, service changes appear up to 15 seconds late.
- Scripts that delete a user who does not exist get a 404 instead of a success, and unknown roles get a 400. (#369)

### Changed

- **The disk throughput chart and the swap value of a node are gone.** No node ever reported them. Disk usage stays. (#338)
- The settings overview calls registries and storage buckets "Configured". It said "Authenticated" and "Storage Ready" without testing them. (#333)
- Checkboxes, radio buttons and dropdowns follow the theme of the console, not the look of the browser.
- Testing a bucket shows the real answer of the server and no longer saves anything. (#342)
- In the API, `finishedAt` of an update is left out until it ends, and the push webhook always sends lists. An invite with an unknown role makes a member. (#369)

### Fixed

- **Backup plans and buckets that could not be saved no longer look saved.** The stored ones stay on screen, with the reason. (#329)
- **A backup kept only on the server is no longer shown as a failure.** (#335)
- **A running update still shows after you reload or leave the page.** Its button stays locked until the update ends. It looked idle again, as if nothing was running.
- **Several console tabs can stay open over plain HTTP.** From the third tab on, pages could hang. (#367)
- Turning off or deleting a late backup schedule no longer sends a false recovery message. (#296, #371)
- The health history shows the current reason a service is down, not the first one. (#295)
- A service without a memory limit no longer shows a multiple of the memory of its server. Its settings say "No limit". (#246)
- A failed update check no longer leaves "Up to date" on screen. (#341)
- The metrics chart of a service is empty when the chosen range has no data. It kept showing the previous range. (#336)
- Compose services no longer show a restart policy that Tako made up. (#337)
- On the nodes page, the update button and the links no longer stick out of a narrow card.
- A failed change of the visitor countries or the placeholder page setting shows the reason. (#343)

## [0.6.2] - 2026-12-23

Reliability release: it fixes the medium-priority bugs of the audit. No new features.

**Before you update**

- Take a snapshot. This release adds one database migration, and a rollback restores containers, not the database.
- Update the server and the console together. An older console cannot show the health history of a service in maintenance.
- Update the agent on every node. Cancelling a Compose deploy and recovering one after a master restart need it.
- Set CPU and memory limits and replicas of Compose services in the compose file. Tako now refuses them. (#245, #277)
- Enter your handle and time zone again under **Profile**. They start empty. (#308)
- Scripts that call `POST /audit-logs` get a 405. (#334)

### Changed

- **A new number of replicas takes effect right away.** Tako redeploys the live version with it; before, nothing happened until the next deploy. Other settings that were saved but not deployed go live with it. (#277)
- **Compose services refuse CPU and memory limits, more than one replica and autoscaling.** They were saved and shown but never applied. Creating a service with limits still works, but the limits are dropped with a warning. (#245, #277)
- **Cancelling a Compose deploy, or running out of time, undoes it.** Its new containers used to keep running. The previous version is deployed again, also with automatic rollback off, and a first deploy is removed. Volumes are kept. Nodes need the updated agent. (#253)
- **After a push, only the newest commit is deployed.** Older ones still in the queue are marked as skipped. (#244)
- **Preview addresses contain the service name:** `<commit>-<service>.<ip>.sslip.io`, from the next deploy on. Two services on the same commit used to share one. (#275)
- **Wildcard domains and localhost are HTTP only.** No certificate can be issued for them, so turning SSL on is refused. (#278)
- Creating a service with a domain that is already in use fails with a 409 and creates nothing. The domain used to be dropped silently. (#273)
- **Handle and time zone belong to each user.** All users shared one setting before. Members can change their own. (#308)
- **Only the server writes the audit log.** Entries carry a category and whether the action worked. Details such as exact CPU numbers are no longer recorded. (#334)
- **Downloading, pinning or deleting a snapshot answers 502 when the S3 bucket cannot be read** and the snapshot is not known otherwise. It used to be a 404. (#324)
- **Verifying a domain changes nothing.** It used to replace the saved console domain. A saved domain is checked about 10 seconds after the save and then every 5 minutes. (#359)
- Saving several settings at once saves all or none, and saving the console domain fails when its route cannot be written. (#356)
- A Traefik update reports each node and answers 502 when no node accepted it. (#327)
- A slow node no longer fails an update while it is still building. It fails after 20 minutes without progress or after 3 hours, and an update that succeeds late continues with the other nodes. Older agents send no progress, so in the update to this release a node that needs more than 20 minutes can still be shown as failed. (#266)
- The Compose templates use published images and a random database password for each service. The Microservices template is gone. (#332)
- After a timeout, the master waits up to 150 seconds for the agent to stop the deploy, not 30. (#253)

### Fixed

- **Saving a settings page that was opened by a direct link no longer deletes what is stored.** Notification webhooks, the backup schedule, the console domain and S3 buckets were at risk. (#362)
- **Alerts reach every channel once.** One failing channel no longer costs the others a message or a repeat, and the end of an alert is sent again when it did not arrive. A channel that failed for long can get a new alert up to 30 minutes late. (#280, #281, #282)
- **A failed read no longer looks like an empty list.** Users, invites, registries, snapshots, sessions, passkeys, cron jobs, backup plans, metrics and access logs show the reason, as does an S3 bucket that cannot be read. (#324)
- **"Saved" and "done" appear only when they are true.** Dialogs stay open and actions show the reason when a request fails. (#326, #330, #331)
- When variables are saved but the redeploy does not start, the console says so. (#290)
- A failed read of the settings no longer deletes pending invites. (#352)
- A Compose deploy that a master restart interrupts gets its real result and keeps its steps. Nodes need the updated agent. (#243)
- An update that was cut short is no longer reported as finished. (#265)
- Autoscaling redeploys the version that is live, not the latest commit of the branch. (#269)
- Domains given while creating a service get the right port, and only the first is the primary one. (#273)
- Live updates come back by themselves after a server restart or a slow connection. (#321)
- Maintenance is a state of its own in the health history and does not count against the uptime. (#279)
- The notification test names the channels that failed, and why. (#339)
- A service without a backup plan no longer shows an invented one, and the last plan can be removed. (#325)
- The API description matches what the server sends. Clients generated from it change. (#345)

## [0.6.1] - 2026-12-22

Reliability release: it fixes the critical and high-priority bugs of an audit of the whole codebase. No new features.

**Before you update**

- Take a snapshot. This release adds two database migrations, and a rollback restores containers, not the database.
- Turn SSL on for every domain that must keep HTTPS. The setting was ignored and now counts. (#272)
- Check domains with a port of their own: traffic now goes to that port. (#272)
- Set a GitHub webhook secret if you have none, or pushes stop deploying. (#300)
- Turn path-style on for a self-hosted S3 bucket without wildcard DNS. That setting was ignored too. (#323)
- Repair Compose stacks with a container that keeps crashing or is unhealthy: their next deploy fails and rolls back. (#248)
- Update the agent on every node. Most deploy, volume and routing fixes run there.

### Security

- **The GitHub App could be replaced by a fake one** with a made-up code. Connecting and disconnecting the App now needs an admin and a code that GitHub accepts. (#299)
- **GitHub webhooks without a configured secret are refused.** They used to be accepted unsigned. If pushes stop deploying, set the webhook secret. (#300)
- **Anyone signed in could read every setting,** including invitation tokens. Members now get only the settings the console needs for them, without credentials. (#301)

### Changed

- **A Compose stack no longer starts on an empty volume while its old data lies unused on the node.** After a service was split or created again, its database came up empty. The deploy now stops, names the old volume and says how to use it or start empty. An unused volume of the same name from another stack stops it too. (#242)
- **A node refuses a second service with the same name.** Containers and routes carry that name, so the two would replace each other. Services that already share a name are not renamed; give one of them another name. (#250)
- **Each domain uses its own port and SSL setting.** They were ignored. A domain with SSL off loses HTTPS and its redirect on the next deploy or domain change, so check that setting before you update. Port 80 or 443 on a domain means the port of the service unless the service declares it. (#272)
- **A Compose deploy is live only once its containers stay up.** It takes about 10 seconds longer, and a stack with a container that crashes, fails or is unhealthy now fails and rolls back, even if that container was broken before. (#248)
- **Deploys of one service run one after the other,** and a cancelled or timed-out deploy stops on the node without taking the running version down. One that is already switching over finishes. Containers that a cancelled Compose deploy had already created can keep running. (#253)
- **Stopping, starting, restarting or maintenance on an offline node answers 502** and leaves the status as it was. It used to say it worked. (#256, #270)
- **A rollback restores the Compose file, Dockerfile settings, volumes and ports of that deployment,** and only a deployment that once was live can be restored. An edit that failed to deploy is replaced by the restored version. (#260, #261)
- **An update that cannot go back safely says so.** It ends as `failed` instead of `rolled_back` when the previous version does not really run again, and it does not start when the current image cannot be kept. The first update after this release still uses the old script. (#264)
- **Volume backups without a bucket stay on the node,** as the console says. They used to go to the default bucket. Existing plans keep uploading to it. (#328)
- **A service backup fails when its database dump fails or is empty.** It used to be recorded as complete, without the data. Set the database type to `none` to back up only the configuration. (#288)
- **Buckets with path-style addresses turned off now use `bucket.host` addresses.** The setting was ignored before. Turn path-style on for a self-hosted S3 without wildcard DNS. (#323)
- A volume backup that takes longer than 25 seconds answers 202 and continues in the background. A second backup of the same volume is refused while one runs. (#286)
- **Disconnecting GitHub disconnects every account of the App,** and the dialog lists them. A GitHub App setup must be finished in the browser tab that started it. (#305, #314)
- **The Traefik files of a worker are those on the worker.** The console used to show and change files on the master instead. Files saved that way stay on the master. A worker's `traefik.yml` is read-only. (#255)
- **Verifying the console domain can fail now.** It used to report success whatever the lookup said. A domain behind a DNS proxy such as Cloudflare's does not verify. (#309)
- **The audit log names who really did something.** GitHub, Tako itself and requests without a session are no longer recorded as an administrator, and `github_push_deploy` entries are gone because `deploy_service` already covers them. Older entries stay as they are. (#310)
- **Alerts for a service that is down last until it runs again.** A service in `error` that has a live deployment now alerts too. (#283)

### Fixed

- **Deploying or stopping a service could affect one with a longer name.** With `web` and `web-api` on one node, `web` could still remove the routes of `web-api` or recreate its container without its volumes. (#251, #252)
- **Deploys no longer report success for something else.** A pinned commit that cannot be checked out fails instead of building the branch tip, a route that cannot be written fails the deploy, and a changed Dockerfile setting rebuilds the image. (#249, #263, #268)
- **Secret variables stay secret and are not lost.** Variables entered while creating a service are stored, a masked value never replaces the real one, and an edit is saved completely or not at all. Duplicate names are refused. (#298, #302, #304, #312, #322)
- **A moved service's old containers are really removed.** The master retries until the old node confirms, and the node does not count as drained before that. (#254)
- **Cluster snapshots are complete or fail.** A full disk no longer leaves a broken archive that counts as a backup, and two snapshots in the same second no longer overwrite each other. (#259)
- Domain and maintenance changes made while a node is offline are applied when it returns, and the answer says so. (#257)
- Replacing the domains of a service keeps the old ones when one of the new ones is refused. (#274)
- A node that reconnects quickly no longer stays offline because its old connection ended later. (#247)
- Repository and branch edits of a service are saved. (#303)
- A failed read of the settings no longer clears GitHub connections or repositories. (#306)
- A failed GitHub sync shows an error. (#307)
- Saving the console domain keeps its certificate state and Cloudflare token, and a failed save shows an error. (#309)
- _Your activity_ in the profile lists only your own entries, taken from the latest 200 of the audit log. (#310)
- The console shows why stopping, starting or restarting a service was refused, and says so when a domain change is saved but not live on the node yet. (#256, #257)
- A failed scheduled snapshot waits an hour before the next try, not a minute. (#287)
- Saving the backup schedule keeps the time of the last snapshot, and a finished snapshot keeps the edited schedule. (#297, #340)
- A service backup without a bucket no longer claims it was uploaded. (#289)
- Volume backups that were due while the master was off run once the node is connected. (#285)
- Volume backups can take up to six hours. They were marked as failed after five minutes. (#286)
- A push deploys only services that use exactly that repository, not those with a similar name. (#315)
- Turning auto deploy off for a repository stops deploys on push and survives a sync. (#316)
- Syncing GitHub repositories reads all of them, not only the first 100, and a failed sync no longer clears the list. (#317)
- Deploys wait as long as the health check settings ask for, not 35 seconds. (#267)
- Per-commit preview addresses are closed during maintenance too. (#271)
- Domain and maintenance changes no longer send traffic to old revisions of some services. (#276)
- The revision that just went live is never cleaned up as an old one. (#291)
- A failed Compose deploy leaves the files of the running stack as they were, so it can still be stopped and removed. (#262)
- Changing variables through the API redeploys the service, whichever endpoint is used. (#293)
- **Metrics say when they cannot be read** instead of showing invented or empty values, and the cluster chart shows its history again. (#320)
- Access logs cover all nodes before the limit applies, answer 404 for an unknown service, and no longer include the raw proxy line. (#311, #318, #319)
- Scheduled jobs with a range and a step, such as `1-30/5`, run. (#258)
- Deleting or promoting a domain that does not exist no longer takes the primary mark off another domain. (#292)
- Overlapping container restarts count correctly in the health history. (#294)
- The API checks a project's slug and environment by the same rules as the console. (#344)
- **The Logs tab of a service was always empty.** It shows the log again, in the order it was written, and says why when a log cannot be read. Compose services have a container picker. Logs of containers with a TTY and of exited Compose containers need the updated agent. (#239)
- **A worker that restarts itself now and then no longer counts as restarting for five minutes.** A container is in a crash loop when it restarted three times within five minutes, whatever its total restart count. (#238)

## [0.6.0] - 2026-12-22

### Added

- **Move a service to another node.** _Service Settings, Danger Zone, Move to node_ deploys the running revision on the new node and removes the service from the old one only once that is live; a failed or cancelled move leaves it where it was. Databases, Compose stacks and services with volumes or bind mounts are refused with the reason. The dialog lists the DNS records to change, because a custom domain is down after the move until its record points to the new node. (#151)
- **Service icons.** A service shows its uploaded logo, else the favicon of its primary domain, else the icon of its type. The master fetches and serves the favicon, only from public addresses, so opening the console contacts no service. (#169)
- **Alert rules.** Notification channels can report node disk and memory, offline nodes, services that are down, and failed or overdue backups, with one message when a rule fires and one when it clears. Rules are under _Settings_. A delivery that a channel refuses is now recorded and shown. (#179)
- **Cluster topology.** A third view on the Nodes page shows the master, its workers and the services on each, with offline agents marked. (#164)
- **Backup age on the dashboard.** The last cluster snapshot and each service's last volume backup are listed with their age and location, and failed, overdue or missing backups are flagged. (#180)
- **Delete, download and pin cluster snapshots.** Deleting removes every copy. (#166)
- **Certificate state per domain.** The service page shows the issuer and validity of the certificate each domain is really served with, the dashboard lists the ones that need attention, and channels get an alert 14 days before expiry and at expiry. (#170)
- **Password protection for a domain.** An admin can put HTTP basic auth in front of a service domain. The service's `sslip.io` addresses take the primary domain's users. (#174)
- **Check for a newer image.** An image service can be compared with the registry's current image under its tag. Nothing is pulled or deployed. (#172)
- **Diff when pasting a `.env`.** The preview shows what is added, changed and missing, with secrets masked. Missing variables stay unless you choose to delete them. (#175)
- **Drain a node.** Before maintenance or removal, _Drain node_ keeps new services, deploys and moves off a node and moves the services that can move to a node you pick; the ones that stay are listed with the reason. The node is marked Draining, then Drained, and _Stop draining_ returns it to normal. (#221)
- **Health history of a service.** The service page shows the uptime and a timeline of the last 24 hours and 7 days with every change, its cause and how long it lasted, and the dashboard says since when a service has been failing. Time the master itself was off counts as unknown, not as uptime. (#222)
- A link to the GitHub repository in the navigation. (#219)

### Changed

- **The service terminal is a real shell.** It keeps one session with a PTY, so Tab completion, arrow keys, the working directory and programs like `top` work, and the shell ends when you leave the tab. Nodes need the updated agent; an older one says so. (#163)
- Snapshot retention no longer depends on the schedule. It defaults to 30 days, also deletes the S3 copy, and always keeps the 3 newest and pinned snapshots. (#166)
- A raw `.env` that does not parse is refused with the line of the error instead of being saved. (#175)
- Services that restarted recently or repeatedly are flagged. (#171)
- **The cluster topology is a canvas** that pans, zooms and lets you drag nodes; the arrangement is kept in the browser. (#218)
- **The autoscaler compares its targets with the average per running replica**, as documented, instead of whichever container reported last. (#216)
- Console texts say what things are in plain words and no longer state causes, file names or counts they do not know. (#233)
- The docs text sits next to its table of contents, and a code block is one box. (#234)

### Fixed

- **Services whose names start the same affected each other.** With `web` and `web-api` on one node, stopping, removing or deploying `web` could also remove containers or routes of `web-api`. Nodes need the updated agent. (#210)
- **Running containers dropped out of the metrics** because Docker's stats call took as long as the agent's timeout. (#171)
- A restore lost service pins and notes and replaced the snapshot list. (#166)
- A scheduled snapshot that failed left no record. (#180)
- **A Compose service without a file path could deploy a different stack from the same repository.** The deploy is now refused before anything runs when the file found does not match the stored stack, with the file and setting to change. A stack whose services were all renamed needs its path set once. Nodes need the updated agent. (#217)
- **CPU and memory of a service were those of one container.** They are now the sum over all its containers. (#216)
- The dashboard said "All systems operational" while containers were restarting or unhealthy. (#215)

## [0.5.0] - 2026-12-21

### Added

- **A page for domains with nothing behind them.** A domain attached to a service that has not been deployed, or that is stopped, answers with a plain 503 page that names only the domain, instead of Traefik's bare error. It sends `Retry-After` and `noindex`, and clients that ask for JSON get JSON. Each domain gets its own low-priority route, so a running service always answers first; the console's own domain is left out, and certificates can be ordered before the first deploy. _Settings, Domain_ can hide the small Tako credit on the page. (#176)
- **Nodes are placed automatically.** A node's public IP is looked up in the bundled offline country database on each heartbeat and its pin sits at that country's centre with its flag. Placing or labelling a node by hand makes it manual and the lookup never changes it again, even when its IP changes; _Reset to automatic_ in the location dialog undoes that. A private or unknown address gets no pin. (#102)
- **Restart count and last exit on a service.** Image services report each container's restart count, exit code, start time and whether it was OOM-killed. Compose containers are not reported yet, so a Compose service shows none of this. (#171)
- **Traefik version on a node.** The node's Traefik page shows the version it runs, the upgrade dialog says what changes, and the button is disabled when the node already runs the version this release pins. (#162)
- **Disk prune works on a node.** The agent now implements the `prune` action the console already dispatched: it removes dangling images and, when asked, unused build cache, never volumes, containers or tagged images. The console shows the space the agent actually freed, and a failed prune is reported as failed with the reason. (#191)
- **Pin and notes on a service.** A pinned service sorts first in the services list and shows a pin in its card; a free-text note (up to 4000 characters) sits in the service's General settings for warnings other operators should see. Both are stored on the server for the whole cluster and change nothing about deploys, routing or status. (#173)

### Changed

- **Plain words in the console and docs.** The Nodes page is titled Nodes. Edge node and edge agent are node and agent, telemetry is metrics, control plane is master, and the audit log no longer calls itself immutable, because nothing makes it so. Worker is agent everywhere a user reads it; the `TAKO_NODE_ROLE=worker` value is unchanged. Snapshot copy no longer claims encrypted archives; only the stored S3 credentials are encrypted.
- Stopping a service removes its own routes so its domains fall back to that page, and starting it restores them. A service whose container crashes still gets Traefik's 502.
- The page for undeployed domains is a plain white page with the Tako mark, the domain in a monospace font and one line that says either that nothing has been deployed yet or that the site has been stopped. It has no scripts, links or dark variant.

### Fixed

- **Profile picture upload failed on clusters that had already used schema version 18.** A migration adds the missing `user_avatars` table there. (#165)
- **A Compose service created with a domain had no route.** The domain now gets its only compose service as target, or the request is refused with the services to choose from. (#182)
- **A Traefik upgrade the agent never received was reported as done.** An offline agent now answers 409, a rejected dispatch 502, and only an accepted upgrade is audited. (#162)
- **Selected and hovered cards follow the theme accent** instead of a black border.
- **Placeholder routes broke a node with a dotted sslip.io domain.** `app.1.2.3.4.sslip.io` and the canonical `app-1-2-3-4.sslip.io` produced the same router name, so the placeholder file held duplicate keys and Traefik rejected the whole file, which kept new routes on that node from loading. Router names are now unique per domain. (#176)
- **Node names survive an agent restart.** Registration overwrote the display name with the agent's own id or hostname every time, so renamed nodes reverted after each update. It now fills in the name only while the node has none (empty or still its id) and keeps refreshing the other metadata. (#190)
- **Compose services now match their container telemetry.** Compose containers carry no tako service labels and their names do not reduce to the slug, so restart count and last exit never reached a Compose service. The agent now reads the slug from the Compose project label (`tako-app-<slug>`). Fixed in code, needs a retest on a live cluster with a multi-container Compose service. (#171)

## [0.4.0] - 2026-12-21

### Added

- **Stable installs update from the console.** Update Platform on a stable cluster reads the latest release, resolves its commit, and each node pulls that release's images, recreates its containers in order and checks each one, with the previous release restored if one does not come up. A node only takes an update for its own channel, and its check looks at `ghcr.io` instead of a git remote. A node still on a release whose updater only builds from git needs one manual update first (see Upgrading).
- **The installer installs stable by default.** `install.sh` pulls the release images from GHCR and no longer clones or builds. `--version vX.Y.Z` pins a release and `--nightly` keeps the source build that follows `main`; running `./install.sh` from a checkout or passing `--branch` is nightly too. The channel is recorded in `/opt/tako/channel`, and the installer refuses to move a node to the other channel. A failed pull stops the install instead of falling back to a build. Builds from source now report the `nightly` channel instead of `dev`, and the console's add-node command carries `--nightly` when the master is not stable.
- **Stable images on GHCR.** Pushing a `v*` tag builds `ghcr.io/gettako/tako-server`, `tako-agent` and `tako-console` for amd64 and arm64 and publishes them under the tag, built as the `stable` channel with the tag's commit. Nothing is built on ordinary pushes. Run the workflow by hand with a tag name to publish images for a release made earlier.

- **Switch channel from the console.** Update Platform has a Channel choice. Stable to nightly needs a confirmation; nightly to stable is refused when the latest release has an older database schema or agent protocol than the cluster runs, because an older program would open newer data. Either way a snapshot labelled with the channel and build comes first and the move stops if it cannot be taken, every node checks itself, and workers move one at a time with the master last, each restored to its previous channel if it does not come up. Builds now carry a schema version (the newest migration) and a protocol version (`api/proto/version`, guarded by a test over the `.proto` files). The installer's refusal points at the console.

- **Profile pictures.** _Profile, Change_ uploads a picture; the browser crops the centre square and scales it to 256x256, and the server accepts PNG or JPEG up to 256 KB and 1024x1024, re-encodes it as JPEG (which drops metadata such as GPS) and keeps it in the database, so it travels with snapshots. Without one, the console draws initials on a colour taken from the user id. The picture shows in the account menu, the profile and the users list. A user removes their own, an admin can remove anyone's. The API is `PUT` and `DELETE /api/v1/auth/avatar` and `GET` and `DELETE /api/v1/auth/users/{id}/avatar`. Nothing is requested from Gravatar or DiceBear. (#165)
- **Edit a project.** _Edit project_ on the project page, and next to delete on the project card and table, changes the name, slug, description and environment. A slug that is taken shows the server's message. Services, containers and domains are not touched. (#158)
- **SQLite size on Settings.** The Control Plane line shows the size of the master's database, the main file plus its write-ahead log. `GET /api/v1/system/database` returns it; nothing is shown when the server does not have the endpoint or the database has no file.
- **Node OS logos for SUSE Linux Enterprise and NixOS.** Oracle Linux and Amazon Linux have no logo available and keep the generic Linux one. (#159)
- **Official Tako lockup.** The sidebar, mobile navigation and login show the same logo artwork as the README, light and dark.

### Changed

- **Passkeys are real WebAuthn credentials.** The server makes a one-use challenge (five minutes) for registration and login, registration verifies the attestation and stores the public key under the user who registered it, and login checks the signature against that key and signs in the credential's owner. No authenticator attachment is requested, so the browser offers password managers such as Bitwarden as well as platform keys and security keys, and the key type choice is gone from the console. Credentials are discoverable, so the login button needs no username, and login requires user verification because it skips the two-factor code. Listing returns only your own passkeys, without credential ids. Passkeys registered before this change held only a credential id and are deleted by the migration; register them again. The relying party is the console's origin, taken from the `Origin` header, so passkeys need HTTPS (or `localhost`). Tested against a software authenticator; not yet tested live with Bitwarden. (#144)

- **New look for the console.** Inter for text, Plus Jakarta Sans for headings, and a self-hosted Iosevka (latin, regular) in place of Geist Mono, never below 12px. Light theme is warm neutrals with a terracotta accent; dark is slate. Corners are square, there are no shadows, and animations use one set of durations and one easing and respect reduced motion. Metrics use tabular numbers. The login keeps two panels, with a plain description of Tako on the left.
- **Node lists show the OS as a logo only.** Cards and the table drop the OS text and keep the location; the full OS name and version are the logo's tooltip and accessible label. The node page shows the logo with the full text. (#159)
- **Upgrading Traefik asks first.** The button on a node's Traefik page opens a confirmation that says the Tako-pinned image is pulled and the container recreated, that ingress on the node is briefly interrupted, and that certificates and dynamic config are kept; unsaved editor edits are called out. It is disabled while the agent is offline, and the done state says the upgrade was dispatched rather than finished. The old text promised the latest image and zero downtime. Showing the node's current Traefik version is still open. (#162)
- **Agent & Engine card on the node page** shows the agent version with how its build compares to the master, the kernel version and the current network rx/tx.

### Removed

- **Personal access token git connections.** The console let you paste a token for GitHub, GitLab or Gitea and reported the account as connected without checking the token, storing it, or using it to clone. It also wrote two invented repositories into the synced list. The token tab and the GitLab and Gitea choices are gone, and connections of that kind that an older console saved are no longer shown, along with their repositories. The GitHub App is the only way to connect a provider. (#148)

- **Gimmicks and invented numbers in the console.** The login map and latency cards, the fake handshake stages on the loading screen, the node page's Agent Report tab (it repeated the gauges above it), its load average (computed from CPU percent), the hardcoded "Mount /var/lib/docker healthy", "overlay2 pool" and "mTLS 1.3" lines, and the cluster charts' invented fallback values and the synthetic node chart (an empty state is shown instead). The L-shaped corner marks were tried and removed.
- **Sign in with a QR code and the Login app.** The login page's QR option, the Settings page for pairing the mobile Login app, and the code behind them are gone.
- **DiceBear avatars.** The server no longer builds DiceBear URLs for the users list, `/me` and the audit log, and the CSP no longer allows the host. (#165)

### Fixed

- **Compose from git without a compose path no longer fails to deploy.** Creating a compose service stored the Dockerfile default in the field the agent reads as the compose file path, so the first deploy ran the repository's Dockerfile as a compose file and stopped with "Top-level object must be a mapping". New compose services now keep the field empty and the agent finds `compose.yaml`, `compose.yml`, `docker-compose.yaml` or `docker-compose.yml` itself. Compose services created earlier that still hold the old default are treated as having no path. Dockerfile services are unchanged. A compose service's path can also be cleared again in settings to return to auto-detect; before, an empty value was ignored. (#147)
- **Passkey login no longer accepts a bare credential id.** `POST /api/v1/auth/passkey/login` compared the posted id with a stored one and issued a session for the first user, with no challenge or signature, so anyone who learned a credential id could sign in as the admin. (#144)
- **The installer no longer dies without a terminal.** Run from `curl | bash` with no controlling terminal (cron, CI, ssh without `-t`), it failed at the first prompt with `/dev/tty: No such device or address`. The prompts now take their defaults, and a worker install with no terminal says to pass `--master` and `--token` instead of guessing.
- **Update availability on a stable cluster.** It read the latest-release endpoint, which hides pre-releases, so a cluster whose releases are all pre-releases always showed an unknown update status. It now reads the newest release including pre-releases and compares its commit with the running build.
- **Notification test and channels are honest.** A test alert with no channel configured reported success through a "Synthetic Broadcast Pipeline"; it now fails and says no channel is configured. The Telegram bot is tested for real, and the saved bot token is used when the console sends back the masked value. The email and SMTP settings are removed because the server has no email sender, and so are the four event subscription checkboxes (node outage, security, backup failure, deploy failure) that nothing read. Deployment results (live, failed, rolled back) go to Discord, Slack and Telegram as before; the README and docs now say only that. (#149)
- **Deployment history no longer invents logs or steps.** For a deployment with no stored steps or logs, the console made up a build log (a Go syntax error for failed ones, a BuildKit transcript with a fixed 10:14 clock for successful ones) and a step list with invented durations. It now shows what the server recorded: steps from the stored step list or the stored log text, and "No logs were recorded for this deployment" when there are none. (#150)
- **Code editor line numbers followed the wrong scroll.** In the Traefik config editor the gutter scrolled apart from the code. The gutter, the highlighted layer and the textarea now share one scroll container, so wheeling over the gutter scrolls the code too, and the highlight layer's line height no longer overrides the editor's 20px. (#161)
- **A compose service with its own networks answered 502.** Traefik sits on `tako-network`, and a service whose compose file defines networks of its own was never attached to it. The agent now connects each container a domain route points at to `tako-network` before writing the route, and a failed attach fails the deploy. (#157)
- **Charts were small inside wide padding.** The cluster, node and service charts had a fixed height against a wider viewBox, which left bars on both sides; they now size from their width.

## [0.3.1] - 2026-12-19

### Added

- **Reset a lost password from the host.** `tako user reset-password <email>` on the master asks for a new password (or prints a random one with `--generate`), signs the account out everywhere and records the reset in the audit log. The installer puts `tako` in `/usr/local/bin`; on an older master use `docker exec -it tako-server /app/tako-server user reset-password <email>`.

### Fixed

- **A failed image pull is reported as the failure.** With wrong registry credentials the 401 was logged as "pull skipped or offline", the deploy went on to create a container from an image that was not there, and it failed about 35 seconds later with "No such container". Now the deployment fails at once with `pull failed: ...` and the registry's reason. A local copy is used only when the pull fails without registry credentials and the image is already on the node, and the log says so. A container that cannot be created also fails the deploy instead of logging "simulated". (#117)
- **An autoscale step replaces the live revision instead of adding one.** Every scale step redeployed as a new revision and the previous one stayed up under preview retention, so under sustained autoscaling the node ran several revisions' containers at once, far above `maxReplicas`, and the count did not settle on `replicas`. An autoscale deployment now removes the containers (and per-commit routes) of the revision it replaces once the new replicas carry the traffic, so only the one in-flight revision overlaps during a step. Older revisions kept for rollback from real deploys stay. (#116)
- **Scaling no longer leaves containers behind.** Each autoscale step redeploys the live revision, but replicas of the previous count were not removed: going from 1 to 2 kept the unsuffixed container, and going from 3 to 2 kept the third replica, so the node ran more containers than `replicas` and `maxReplicas` allowed. After the new replicas are healthy and routed, the agent now removes the revision's containers that are not part of the new set. (#116)
- **Autoscaling now changes the number of running containers.** It only edited the `replicas` value, so the console showed 2 or 3 replicas while one container ran. A scale up or down now redeploys the live revision with the new replica count (Git services stay on their current commit, so scaling never ships newer code), shown in the deployment list as an autoscale deployment. No further scale change is made while that deployment is still running. A redeploy per step takes as long as a normal deploy; scaling without one is not built yet. (#116)
- **The live deployment is the one the canonical host serves.** After a redeploy, the previous revision's per-commit route file kept the same canonical `sslip.io` host at the same priority, so Traefik could keep sending traffic to the old container while the new deployment showed `live`. Per-commit routes now rank below the service's own route, so the live deployment always wins. The old container still stays for rollback, as set by the preview retention. (#119)
- **Changing a password signs out the account's other sessions.** A session opened before the change kept working, so a stolen or forgotten session survived a password change. The session that made the change stays signed in. (#118)

## [0.3.0] - 2026-12-19

### Added

- **Edit a node's label and location in a dialog.** _Actions, Edit label and location_ on the node page (or click the location under the node name) opens a dialog with a mini map to click or drag a pin, latitude and longitude fields, and the label shown for the node on the Live map. The label can be set without a position, and _Remove from map_ keeps it. Replaces the Map location card on the node page. The API accepts `PUT /api/v1/nodes/{id}/location` with only `city` to change the label, and the node response carries `label`. The node's own name is not editable here: the agent reports its name every time it reconnects, so a rename would not stick.
- **Visitor countries on Live.** An admin can turn on _Visitor countries_ so each request is drawn from the country it came from instead of at the node. The server resolves the country offline from a DB-IP Lite Country database built into the image (CC BY 4.0, credit shown on the map); only the country code is sent to the browser and no address is stored. Off by default, and not offered when the image has no database. `GET /api/v1/ingress/visitor-country` reports the state, and access log entries carry `country` when it is on. Behind a proxy, set Traefik `forwardedHeaders.trustedIPs` so the logged address is the visitor's.
- **Move a service to another project.** _Service settings, Danger Zone, Move service._ Only the grouping changes: the container is not restarted, and domains, volumes and deployment history stay. The dialog lists the shared variables the service gains, loses or receives with a different value on its next deploy (names only). Admin only, audited as `move_service`. The API is `POST /api/v1/services/{id}/move` with a `GET .../move-preview` for the variable changes. A move is refused when the target project already has a service with the same slug.
- **Place a node on the map.** A node has no position until you give it one. Click **Place** next to a node listed under "Not on the map" on **Live** and click the map, drag a pin to move it, or type latitude, longitude and an optional city on the node page (**Map location**). _Remove from map_ takes it off again. Admin only. The API is `PUT` and `DELETE /api/v1/nodes/{id}/location`, and the node response carries a `location` once one is set. Nothing is derived from the node's IP address.

### Changed

- **Calmer Live map.** On screens 1280px and wider the access log is a side panel with a _Log_ button to hide it and a handle to drag its width (double click resets; both remembered per browser); the map gets the full height. Smaller screens keep the log under the map, and a phone opens on the map. Nodes are dots until you hover or select one (a node that is down keeps its label). Nodes without a position collapse into one "N nodes not on the map" chip. The status and master pills are one, and the legend is a tooltip.
- **Create Service is one form.** The three-step wizard is gone. The deploy type (Application, Container Image, Compose) is a segmented control under the title, and one scrolling form holds Source, Service and a folded Advanced section (node, CPU and RAM, ports, restart policy, volumes, environment). Advanced shows a one-line summary and opens itself, scrolling to the field, when a check inside it fails. Deploy is always in the footer. Selected cards and toggles keep a 1px border and change its color.
- The sidebar no longer shows the "Edge Orchestrator" line under the logo, and the platform update dialog is wider.
- Dependencies are at their latest releases in the server, agent, API module and console (gRPC 1.86, Docker client 28, Next.js 16.5, TypeScript 7.1). The README is rewritten.

### Removed

- The console no longer calls `ipwho.is` or `api.country.is`. Opening it used to send every node's public IP, and the admin's own IP, to those two services, and the answers were cached in the browser for good. Nodes are no longer placed on the map from their IP address, and when a lookup failed the pin sat at coordinates made up from the IP digits. A node now stays off the map, listed beside it, until it is given a position.
- Data on **Monitor** and **Live** that was generated instead of measured: access log lines made up when Traefik had none, node latency from a distance formula plus random jitter, the hardcoded gRPC version, client countries chosen by hashing the IP, a default "top origins" split, the system log tab (including an edge failover Tako does not have), the **Block** button that blocked nothing, the Live Telemetry Stream tab, and the "mTLS Verified", "p50 4ms" and "100% Healthy" lines. The topology tab is gone from **Monitor**; the map lives on **Live**. The node page's Ping button, which timed a request to the server rather than to the node, and its invented telemetry log are gone too; the tab now shows the last values the agent reported.

### Fixed

- **Domain path routing works.** A domain with a `path` now serves only that prefix instead of every request on the host, and `internalPath` is stored and returned. With `internalPath` `/` the prefix is stripped, so `/api/hello` reaches the app as `/hello`; another `internalPath` replaces the prefix. Paths must start with `/`. Docker Compose services ignore paths. (#112)
- **Auto-rollback restores the target's environment variables.** A rollback deployment used the current, possibly broken, env and failed its health check for the same reason. Deployments now snapshot their env (secrets stay encrypted) and a rollback puts it back. Deployments from before this change have no env snapshot and keep the current env. (#113)
- **A dead replica leaves the load balancer.** When one replica of a multi-replica service stops or is killed, the agent drops it from the Traefik server list and adds it back when it runs again, so the other replicas serve every request instead of returning 502 for the dead one. (#111)
- The access log on **Live** shows each Traefik line once, with the time the server recorded, instead of repeating the latest lines as new ones every 1.4 seconds. P95 and requests per second come from the last 60 seconds of real requests and show a dash when there are none.
- A Container Image service could not be created when no GitHub App was connected: Next did nothing and said nothing. Source fields are now checked only for the deploy type and method that use them.
- Public URL in the create dialog no longer starts with a made-up repository.
- With a long project and service name the breadcrumb pushed the theme toggle and avatar off the screen. It now truncates, and on a phone only the current page shows next to the Tako link.
- On a phone the search button is an icon without a border.

## [0.2.0] - 2026-12-18

### Added

- Updating one node from its card, from the node page or from the **behind master** badge now runs the same checked update as the whole cluster: preflight, build, restart, verification and rollback, with the result in the **Nodes** page.
- A node whose update fails or rolls back reports the last lines of its updater log, shown in the update dialog. A worker that rolls itself back is now reported as soon as it is back, not after the 20 minute timeout.
- The cluster update checks every selected node before it starts (git checkout and `origin` reachable, Docker and Compose answering, build cache readable, about 3 GB free) and refuses with the node and the reason when one fails, touching nothing.
- The update dialog lists the titles of the commits that will come in (the first 30 when more are waiting, with the rest counted), not only how many.
- **Update the whole cluster from the console.** _Update Platform → Whole cluster_ takes a database snapshot, then, per node, builds the new commit while everything keeps running, restarts the services in order, and checks them: the server answers `/health`, the console stays up, and the agent reaches the master on the new build. Workers go one at a time, the master last. A node that fails its checks gets its previous containers back and the run stops there, so nodes behind it are not touched. Progress and the outcome of each node are shown in the dialog and at `GET /api/v1/system/ota`. A rollback restores containers and the checked-out source, not the database; the snapshot id is shown for that. The update can be limited to chosen nodes, so one node can be tried first. Only the git-build install is supported; there are no registry images yet.
- Server and agent now carry the git commit, channel and build time they were built from. Agents report them with every heartbeat; node cards show the real build (for example `dev+43ddb30`) and badge an agent that is behind, ahead of or different from the master. The hardcoded `v1.0.0` is gone: a node that does not report a build shows none. Builds started by the installer, the update action or the documented manual command stamp the commit; images built any other way report `dev+unknown`.
- Updating an agent, Traefik or the platform is refused while deployments are queued, building or deploying, and lists them; the console asks whether to update anyway (`force`). A stopping agent now waits up to five minutes (`TAKO_SHUTDOWN_GRACE`) for running deployments to finish; the agent service sets `stop_grace_period: 6m`.
- Workers can join with `--no-traefik` when ports 80/443 belong to another platform. The node enrolls and deploys normally, the console marks it "No ingress", and `install.sh --enable-traefik` adds Traefik later without enrolling again. Nodes report their ingress state (active, disabled, degraded) with every heartbeat.
- The create-service GitHub picker lists the repositories synced from the
  connected GitHub App per account, and private repositories clone with a
  short-lived installation token that is never stored or logged.
- Mobile console: bottom tab bar, compact page headers, and tidied
  service and Connect Node layouts at phone width.
- `TESTING.md`: a manual testing checklist recording what has been
  verified live, what failed, and what still needs a human.

### Changed

- On a node installed with `--no-traefik`, adding a domain is refused (HTTP 409, code `no_ingress`) in the API, the service settings and the create dialog, instead of being saved and never routed. Domains already there stay listed, marked **Not routed**, without a TLS or HTTPS badge, and can be removed. A node that has not reported its ingress yet is treated as unknown, not as having none, and a node whose Traefik is down only warns.

### Removed

- The `certificateType` field of service domains, and the `custom` SSL mode with `custom_cert` and `custom_key` in the console domain settings schema. They were stored or documented but never used: every domain gets a Let's Encrypt certificate, and no custom certificate could be provided.
- `POST /api/v1/nodes/{id}/update` and the `all`, `agents`, `control-plane`, `server` and `console` targets of `POST /api/v1/system/update`, together with the agent's `update-agent` and `update-control-plane` actions. They restarted services with no checks and no way back. Use `POST /api/v1/system/ota` (optionally with `nodeIds`); `system/update` now only accepts `traefik`. A node that still runs a version from before the checked update cannot start it; update it once with the manual command in the upgrading guide.

### Fixed

- Compose services no longer stay unhealthy after their node's agent restarts (for example during an update) while their containers run fine. Recovery matched the slug the agent guessed from the container name, which is wrong for Compose names such as `tako-app-<slug>-<service>-1`; the server now matches the container name to the service with the longest slug that prefixes it, and ignores the guess for containers without service labels.
- `lastOomAt` of an OOM-killed service came back as `0001-01-01T00:00:00Z` instead of the kill time.
- The service metrics endpoint no longer pads its grid with the latest sample: it returns the real samples of the range with their own timestamps (at most one per step), so old times no longer show current numbers and a container that is gone no longer looks alive.
- A service killed by the kernel for exceeding its memory limit is now visible: the agent reports each OOM kill, Tako records it as a `service_oom_killed` audit entry, the service API returns `oomKills` and `lastOomAt` (last 24 hours), and the service overview shows a warning with what to do. Docker restarts the container, so the status stayed healthy before and nothing said why the app kept dying.
- Service metrics no longer freeze on the last sample when a container is gone: the agent drops it from its telemetry, and the server stops serving a sample older than 90 seconds as current. The agent's Docker event watcher also resubscribes after a stream error instead of stopping.
- Deploying a tag no longer rewrites the service's branch: the tag is recorded on the deployment and the service keeps the branch it was configured with, also after a rollback or a reconciled deploy.
- Creating a service on a node that is not registered is refused instead of inventing a node for it.
- The raw `.env` editor accepts lines that start with `export `.
- The GitHub App private key, client secret and webhook secret are stored encrypted. An install that saved them in plaintext is migrated once at startup (logged), with no action needed. Snapshots already left the app config out.
- A GitHub App created from Tako registered its webhook at `/api/webhooks/github`, which does not exist, so push and tag auto-deploy never fired. New apps register `/api/v1/webhooks/github`, and an existing app still on the old URL is repaired the next time repositories are synced (only that exact old path is rewritten).
- Login sessions now survive a server restart and an OTA update: they are stored in SQLite (only a hash of the token), last 24 hours like the cookie, and logout, revoking one session and revoking all others still take effect at once. The session list in Settings shows these real sessions. Login rate limiting still resets on restart, on purpose. Snapshots never include sessions, and restoring a snapshot signs everyone out.
- Update availability is now real: a dev or nightly build asks GitHub how many commits `main` is ahead of the running commit and shows Update available, Up to date, or Update status unknown (for a build that is not a pushed commit, or when GitHub cannot be reached). The invented `v1.4.2-edge` fallback and the claim of a zero-downtime update on GHCR are gone.
- The system version check no longer reports an update whenever the running version string differs from the latest release tag; with commit-based builds it cannot compare them, so it claims none until #69.
- A deployment interrupted by an agent or server restart is now resolved within seconds instead of staying in building/deploying: the master checks the deployment's containers and route and marks it live or failed with a reason. Agents report deployment state with every heartbeat, so update the server and the agents together. Compose deployments are not reconciled yet.
- A worker install where Traefik cannot bind 80/443 now fails with the Traefik log instead of reporting success.
- Compose stacks: each domain now picks the Compose service and port it routes to, so two domains of one stack can reach different containers. Existing domains without a target keep working. A target that is not in the compose file is rejected.
- Terminal, exec and logs accept Compose service names, including a
  custom `container_name`, instead of refusing them as outside the
  service scope.
- Hardcoded status cards are gone: the DNS instructions card that claimed
  a CNAME to a domain that does not resolve, and the sidebar master
  daemon card that was always green. One honest DNS hint remains in the
  add-domain form.
- Returning from configuring an installed GitHub App lands back in Tako
  with a success message naming the account and synced repository count.
- The dashboard fleet RAM total is rounded instead of showing a raw
  float.
- Traefik is pinned to v3.8.3 everywhere instead of floating on
  `latest`; bumps are deliberate per release.

## [v0.1.0] - 2026-12-17

First public beta. TAKO is a self-hosted deploy platform: a small Go agent
on each server dials out to the master, so workers open no inbound
management ports. State lives in embedded SQLite.

### Added

- One-command installer for the master and for worker nodes, with port
  preflight checks and localhost-bound console/API/gRPC by default.
- Mutual TLS for the agent-to-master gRPC connection: internal CA on the
  master, CA fingerprint pinned through the console install command,
  per-node certificates from one-time enrollment tokens, automatic renewal
  and revocation. No certificate handling for the user.
- Deploy from GitHub (Dockerfile), Docker Compose stacks, or pre-built
  container images, with health checks and automatic rollback on failure.
- Domains with automatic Let's Encrypt HTTPS, per-domain container port,
  and DNS verification.
- Persistent volumes and bind mounts, multi-port publishing including UDP.
- Environment variables with a bulk Raw .env editor and secret masking.
- Watch paths and tag triggers for auto-deploy, deployment cancellation
  and a global deployments queue.
- Cluster snapshots to local disk or S3-compatible storage, scheduled
  backups, and per-service volume backups with restore.
- Cron jobs per service, CPU/memory limits, replicas, maintenance mode.
- Teams with invites and roles, two-factor authentication, passkeys,
  audit log, access logs, and notifications.
- Uninstaller for master and worker (`--uninstall`, `--purge`,
  `--dry-run`), and node removal with optional machine cleanup from the
  console.
- Documentation at [docs.gettako.dev](https://docs.gettako.dev), including
  security, upgrading, managing nodes, and troubleshooting guides.

### Known limitations

- A domain on a Compose service cannot yet choose which container in the
  stack it routes to.
- The worker installer expects ports 80/443 for its own Traefik; on a
  host shared with another proxy, run the agent without it for now.
