package api

import (
	"fmt"
	"strings"

	"gettako.dev/tako/internal/store/db"
)

// restoreWrites is printed by a restore script right before the first change that is not undone when
// the script fails.
const restoreWrites = "tako-restore-writes"

// restoreScript loads the dump in file with the tools of the container, and deletes the file. It
// first asks the server in the container whether it is the engine the dump came from.
func restoreScript(file, dbType, dbName, dbUser string, envVars []db.ServiceEnvVar) string {
	return fmt.Sprintf("f=%s\nw=%s\ntrap 'rm -f \"$f\"' EXIT\n", shellQuote(file), restoreWrites) + restoreCommands(dbType, dbName, dbUser, envVars)
}

func restoreCommands(dbType, dbName, dbUser string, envVars []db.ServiceEnvVar) string {
	switch dbType {
	case "postgres":
		// One transaction: a failure leaves the database as it was.
		return fmt.Sprintf(`p() { psql -X -q -v ON_ERROR_STOP=1 -U %s -d %s "$@"; }
p -c 'SELECT 1' >/dev/null || { echo "PostgreSQL did not answer"; exit 1; }
p --single-transaction -f "$f" 2>&1 >/dev/null`, shellQuote(dbUser), shellQuote(dbName))

	case "mysql", "mariadb":
		user, pass := dbUser, findEnvValue(envVars, "MYSQL_PASSWORD", findEnvValue(envVars, "MYSQL_ROOT_PASSWORD", ""))
		// Triggers and views need more than the rights of one database.
		if root := findEnvValue(envVars, "MYSQL_ROOT_PASSWORD", ""); root != "" {
			user, pass = "root", root
		}
		script := fmt.Sprintf(`export MYSQL_PWD=%s
c=$(command -v mysql || command -v mariadb)
v=$("$c" -u %s -N -e 'SELECT VERSION()') || { echo "the database server did not answer"; exit 1; }
isMaria() { grep -qi mariadb; }
if head -n 4 "$f" | isMaria; then echo "$v" | isMaria || { echo "the dump is from MariaDB and this server is MySQL"; exit 1; }
elif echo "$v" | isMaria; then echo "the dump is from MySQL and this server is MariaDB"; exit 1; fi
echo "$w"
"$c" -u %s`, shellQuote(pass), shellQuote(user), shellQuote(user))
		if dbName != "" {
			script += " " + shellQuote(dbName)
		}
		return script + ` <"$f"`

	case "redis":
		// A second server loads the dump and the real one copies it as its replica. That replaces all
		// keys at once, also with an append-only file, and a dump that does not load changes nothing.
		auth := ""
		if pass := findEnvValue(envVars, "REDIS_PASSWORD", ""); pass != "" {
			auth = "REDISCLI_AUTH=" + shellQuote(pass) + " "
		}
		return fmt.Sprintf(`d=$(mktemp -d) && mv "$f" "$d/dump.rdb" || exit 1
t() { %sredis-cli "$@"; }
port=16399
s=
end() { [ -n "$s" ] && { t replicaof no one >/dev/null; kill "$s" 2>/dev/null; }; rm -rf "$d"; }
trap end EXIT
[ "$(t ping)" = PONG ] || { echo "the server did not answer"; exit 1; }
redis-server --port "$port" --bind 127.0.0.1 --dir "$d" --dbfilename dump.rdb --save "" --appendonly no --repl-diskless-sync-delay 0 >"$d/log" 2>&1 &
s=$!
until [ "$(redis-cli -p "$port" ping 2>/dev/null)" = PONG ]; do
  kill -0 "$s" 2>/dev/null || { s=; echo "the dump did not load:"; grep -iE 'error|wrong|unexpected|version|fatal' "$d/log" | tail -n 3; exit 1; }
  sleep 1
done
echo "$w"
[ "$(t replicaof 127.0.0.1 "$port")" = OK ] || { echo "the server refused to copy the data"; exit 1; }
n=0
until t info replication | grep -q 'master_link_status:up'; do
  n=$((n+1)); [ "$n" -gt 1800 ] && { echo "the data was not copied within 30 minutes"; exit 1; }
  kill -0 "$s" 2>/dev/null || { echo "the copy stopped:"; tail -n 3 "$d/log"; exit 1; }
  sleep 1
done
[ "$(t replicaof no one)" = OK ] || exit 1
t bgsave >/dev/null
true`, auth)

	case "mongodb":
		// Its users stay as they are: those in the dump may have other passwords than the service.
		cmd := `mongorestore --archive="$f" --nsExclude 'admin.system.*'` + mongoAuth(envVars)
		return cmd + " --dryRun >/dev/null 2>\"$f.log\" || { tail -n 3 \"$f.log\"; rm -f \"$f.log\"; exit 1; }\nrm -f \"$f.log\"\necho \"$w\"\n" + cmd + " --drop --stopOnError"
	}
	return "exit 1"
}

func mongoAuth(envVars []db.ServiceEnvVar) string {
	user := findEnvValue(envVars, "MONGO_INITDB_ROOT_USERNAME", "")
	if user == "" {
		return ""
	}
	return fmt.Sprintf(" --authenticationDatabase admin -u %s -p %s", shellQuote(user), shellQuote(findEnvValue(envVars, "MONGO_INITDB_ROOT_PASSWORD", "")))
}

// databaseReadyScript succeeds once a new database is past its first start. The images set
// themselves up with a server that listens on a socket or on localhost only, and then restart it.
func databaseReadyScript(dbType string) string {
	switch dbType {
	case "postgres":
		return "pg_isready -q -h 127.0.0.1"
	case "mysql", "mariadb":
		return `"$(command -v mysqladmin || command -v mariadb-admin)" ping -h 127.0.0.1`
	case "mongodb":
		return `mongosh --quiet --host "$(hostname)" --eval 'db.hello().isWritablePrimary' | grep -q true`
	}
	return "redis-cli ping"
}

// dumpTarget is the database and user a dump or restore works on. No database means all of them.
func dumpTarget(dbType, dbName, dbUser string, envVars []db.ServiceEnvVar) (database, user string) {
	switch dbType {
	case "postgres":
		if user = dbUser; user == "" {
			user = findEnvValue(envVars, "POSTGRES_USER", "postgres")
		}
		if database = dbName; database == "" {
			database = findEnvValue(envVars, "POSTGRES_DB", user)
		}
	case "mysql", "mariadb":
		if user = dbUser; user == "" {
			user = findEnvValue(envVars, "MYSQL_USER", "root")
		}
		if database = dbName; database == "" {
			database = findEnvValue(envVars, "MYSQL_DATABASE", "")
		}
	}
	return database, user
}

// restoreFailure turns the output of a restore script that failed into its reason, and says whether
// the data may have changed.
func restoreFailure(out string) (reason string, wrote bool) {
	before, after, wrote := strings.Cut(out, restoreWrites)
	if wrote {
		before = after
	}
	reason = strings.Join(strings.Fields(before), " ")
	return strings.ToValidUTF8(reason[max(0, len(reason)-300):], ""), wrote
}
