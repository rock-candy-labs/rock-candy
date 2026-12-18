#!/usr/bin/env bash
# Builds a fictional scenario in /tmp/rock-candy/demo, away from your real data:
# two products, Library and Events, that share web-app and auth-service.
set -euo pipefail

demo=/tmp/rock-candy/demo
root=$(cd "$(dirname "$0")/.." && pwd)
rm -rf "$demo"
mkdir -p "$demo/repos" "$demo/remotes"
(cd "$root" && go build -o "$demo/rock-candy" .)
export ROCK_CANDY_HOME="$demo/home"
rc="$demo/rock-candy"

# file <repo> <path>: writes stdin
file() { mkdir -p "$(dirname "$demo/repos/$1/$2")"; cat > "$demo/repos/$1/$2"; }

file auth-service README.md <<'END'
# auth-service
Signs users in. `GET /session` returns the user of a token.
END
file auth-service server.js <<'END'
const http = require("http");
const sessions = { "demo-token": { id: 7, name: "Ana", roles: ["reader"] } };

// GET /session, header Authorization: Bearer <token> -> { id, name, roles }
function session(req) {
  return sessions[(req.headers.authorization || "").replace("Bearer ", "")];
}

http.createServer((req, res) => {
  const user = session(req);
  res.writeHead(user ? 200 : 401, { "content-type": "application/json" });
  res.end(JSON.stringify(user || { error: "invalid token" }));
}).listen(process.env.PORT || 4001);
END
file catalog-service README.md <<'END'
# catalog-service
Searches books. `GET /books/:id` returns a book.
END
file catalog-service server.js <<'END'
const http = require("http");
const books = { 1: { id: 1, title: "Frankenstein", copies: 2 }, 2: { id: 2, title: "Dracula", copies: 0 } };

// GET /books/:id -> { id, title, copies }
http.createServer((req, res) => {
  const book = books[req.url.split("/")[2]];
  res.writeHead(book ? 200 : 404, { "content-type": "application/json" });
  res.end(JSON.stringify(book || { error: "not found" }));
}).listen(process.env.PORT || 4002);
END
file loans-service README.md <<'END'
# loans-service
Lends books. Each user may have up to 5 open loans.
END
file loans-service loans.js <<'END'
const MAX_OPEN_LOANS = 3;

// Throws when the user cannot borrow the book.
function checkLoan(user, book, openLoans) {
  if (!user.roles.includes("reader")) throw new Error("not a reader");
  if (book.copies < 1) throw new Error("no copies");
  if (openLoans.length >= MAX_OPEN_LOANS) throw new Error("too many loans");
}

module.exports = { checkLoan, MAX_OPEN_LOANS };
END
file loans-service server.js <<'END'
const http = require("http");
const { checkLoan } = require("./loans");
const AUTH_URL = process.env.AUTH_URL || "http://localhost:4001";
const CATALOG_URL = process.env.CATALOG_URL || "http://localhost:4002";
const loans = []; // { userId, bookId }

// POST /loans/:bookId -> 201, or 422 with the reason
async function lend(bookId, authorization) {
  const user = await (await fetch(`${AUTH_URL}/session`, { headers: { authorization } })).json();
  const book = await (await fetch(`${CATALOG_URL}/books/${bookId}`)).json();
  checkLoan(user, book, loans.filter((l) => l.userId === user.id));
  loans.push({ userId: user.id, bookId });
}

http.createServer((req, res) => {
  lend(req.url.split("/")[2], req.headers.authorization)
    .then(() => res.writeHead(201).end())
    .catch((e) => res.writeHead(422).end(e.message));
}).listen(process.env.PORT || 4003);
END
file events-service README.md <<'END'
# events-service
Schedules events and registers people. Only readers can register.
END
file events-service server.js <<'END'
const http = require("http");
const AUTH_URL = process.env.AUTH_URL || "http://localhost:4001";
const registrations = []; // { event, user }

// POST /events/:id/registrations -> 201, or 403 when the user is not a reader
http.createServer(async (req, res) => {
  const reply = await fetch(`${AUTH_URL}/session`, { headers: { authorization: req.headers.authorization } });
  const user = await reply.json();
  if (!reply.ok || !user.roles.includes("reader")) return res.writeHead(403).end();
  registrations.push({ event: req.url.split("/")[2], user: user.id });
  res.writeHead(201).end();
}).listen(process.env.PORT || 4004);
END
file web-app README.md <<'END'
# web-app
Interface of both products.
END
file web-app api.js <<'END'
// Calls made by the pages. `token` comes from the sign-in page.
const call = (url, token, method = "GET") => fetch(url, { method, headers: { authorization: `Bearer ${token}` } });

export const currentUser = (token) => call("/auth/session", token).then((r) => r.json());
export const borrow = (token, bookId) => call(`/loans/loans/${bookId}`, token, "POST");
export const register = (token, eventId) => call(`/events/events/${eventId}/registrations`, token, "POST");
END

for dir in "$demo"/repos/*; do
  name=$(basename "$dir")
  git init -q -b main "$dir"
  git -C "$dir" add .
  git -C "$dir" -c user.name=Demo -c user.email=demo@example.com commit -qm "Initial commit"
  git clone -q --bare "$dir" "$demo/remotes/$name.git"
  git -C "$dir" remote add origin "file://$demo/remotes/$name.git"
  git -C "$dir" fetch -q
  "$rc" project add "$dir" > /dev/null
done

"$rc" workspace add Library --description "Book search and loans"
"$rc" workspace attach library web-app auth-service catalog-service loans-service
"$rc" link add library https://example.com/library --title "Product document"
"$rc" workspace add Events --description "Schedule and registrations"
"$rc" workspace attach events web-app auth-service events-service

cat > "$ROCK_CANDY_HOME/workspaces/library/instructions.md" <<'END'
# Start
- Present a plan before changing code.

# End
- Summarize what changed in up to five lines.
END

printf 'id,book,status,returned_on\n1,Frankenstein,open,2026-12-01\n2,Dracula,open,\n3,Emma,open,2026-12-05\n' > "$demo/loans.csv"
cat > "$demo/fix-loans.md" <<'ENDPROMPT'
# Goal
Fix loans that are still open although they have a return date.

# Steps
1. Run the script with `check <file>`.
2. For each row, ask whether the book was really returned. Ask everything at once.
3. List the ids that will change and wait for confirmation.
4. Run the script with `return <file> <id>...`, only with the confirmed ids.
5. Check again and summarize the result.

# Cautions
- Change the file only through the script.
ENDPROMPT
cat > "$demo/fix-loans.sh" <<'ENDPROMPT'
#!/usr/bin/env bash
# Usage: run.sh check <csv> | run.sh return <csv> <id>...
# CSV: id,book,status,returned_on
set -euo pipefail

action=$1 csv=$2
shift 2
case $action in
  check) # open loans that already have a return date
    awk -F, 'NR == 1 || ($3 == "open" && $4 != "")' "$csv" ;;
  return)
    new=$(mktemp "$csv.XXXXXX")
    awk -F, -v OFS=, -v ids=" $* " 'NR > 1 && index(ids, " " $1 " ") { $3 = "returned" } { print }' "$csv" > "$new"
    mv "$new" "$csv"
    echo "Changed: $*" ;;
  *) echo "unknown action: $action" >&2; exit 2 ;;
esac
ENDPROMPT
chmod +x "$demo/fix-loans.sh"
"$rc" tool add "Fix loans" --workspace library --when "A returned book still shows as borrowed" \
  --param "CSV file" --changes-data --prompt "$demo/fix-loans.md" --script "$demo/fix-loans.sh"
printf '#!/usr/bin/env bash\ndf -h "$1"\n' > "$demo/disk.sh"
"$rc" tool add "Disk space" --when "See how much is left in a folder" --param Folder --script "$demo/disk.sh"

git init -q --bare -b main "$demo/remotes/state.git"
echo "To try sync, use the address file://$demo/remotes/state.git"
echo "Open it with: ROCK_CANDY_HOME=$ROCK_CANDY_HOME $rc"
