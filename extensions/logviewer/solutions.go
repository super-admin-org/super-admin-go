package logviewer

import (
	"fmt"
	"regexp"
	"slices"
)

// Fix explains an error and how to solve it.
type Fix struct {
	// Title names the problem in a few words.
	Title string
	// Cause says why it happens.
	Cause string
	// Steps are what to do, in order.
	Steps []string
	// Commands are console commands that help. The page shows them and never
	// runs them.
	Commands []string
}

// rule is a fix for the messages that match.
type rule struct {
	match *regexp.Regexp
	fix   Fix
}

func newRule(pattern string, fix Fix) (rule, error) {
	match, err := regexp.Compile("(?is)" + pattern)
	if err != nil {
		return rule{}, fmt.Errorf("log-viewer: the pattern of the suggestion %q: %w", fix.Title, err)
	}

	return rule{match, fix}, nil
}

// solve returns the fix of the first rule that matches, or general advice.
func (a *analyzer) solve(level, text string) (fix Fix, known bool) {
	for _, rules := range [][]rule{a.rules, builtIn} {
		if i := slices.IndexFunc(rules, func(r rule) bool { return r.match.MatchString(text) }); i >= 0 {
			return rules[i].fix, true
		}
	}
	if level == "warning" {
		return Fix{
			Title: "Unknown warning",
			Cause: "The work went on, but something wasn't as expected. No rule knows this message.",
			Steps: []string{
				"Read the fields in the full trace. They say what the application was doing.",
				"If the warning is expected, log it at the info level, so that it doesn't hide real problems.",
			},
		}, false
	}

	return Fix{
		Title: "Unknown error",
		Cause: "No rule knows this message. It probably comes from the application's own code.",
		Steps: []string{
			"Open the file and line shown with the issue. That code returned or reported the error.",
			"Search the log for the request ID in the full trace, to see what else the same request wrote.",
			"Repeat the request in the local environment, where the error page shows the code.",
			`Add the cause to the error where the code returns it, such as fmt.Errorf("loading invoice %d: %w", id, err).`,
		},
	}, false
}

// builtIn are the rules of the extension. The first that matches counts, so a
// special case comes before the general one.
var builtIn = compile([]suggestion{
	// The framework's own checks.
	{`vite has no build|\bvite: `, Fix{
		Title:    "The front end isn't built",
		Cause:    "The application's pages ask for the files of Vite, but public/build has no manifest, so they load without styles and scripts. The admin panel has its own files and isn't affected.",
		Steps:    []string{"Build the files once, or run the development server while you work on them.", "On a server, make the build a step of the deployment."},
		Commands: []string{"npm install", "npm run build"},
	}},
	{`no application encryption key`, Fix{
		Title:    "The encryption key is missing",
		Cause:    "APP_KEY is empty, so the application can't encrypt cookies and sessions.",
		Steps:    []string{"Create a key in .env and restart the application.", "On a server, set APP_KEY in its environment, and give every server the same key."},
		Commands: []string{"laravel key:generate"},
	}},
	{`crypt: |could not decrypt|the MAC is invalid`, Fix{
		Title: "Encrypted data can't be read",
		Cause: "The data was encrypted with another APP_KEY, or it was changed. This often follows a new key, or servers with different keys.",
		Steps: []string{"Check that every server has the same APP_KEY.", "After a change of the key, put the old one in APP_PREVIOUS_KEYS.", "If only old cookies are affected, delete them in the browser and log in again."},
	}},
	{`no database: set DATABASE_URL|the application has none: set DATABASE_URL`, Fix{
		Title: "No database is configured",
		Cause: "The application uses the database, but DATABASE_URL is empty.",
		Steps: []string{"Set DATABASE_URL in .env, such as postgres://user:password@127.0.0.1/name.", "Restart the application."},
	}},
	{`there's no .*view named|view: .* doesn't parse`, Fix{
		Title: "A view is missing or broken",
		Cause: "The code renders a view whose file doesn't exist, or whose template has a mistake.",
		Steps: []string{"Compare the name in the message with the files in resources/views. A dot in the name stands for a folder.", "Correct the name, or add the file.", "Build and restart the application, because a release holds the views of its build."},
	}},
	{`template: .*(executing|can't evaluate|undefined|not defined)`, Fix{
		Title: "A view failed while it rendered",
		Cause: "The template uses a field, method or function that its data doesn't have, or a value that is nil.",
		Steps: []string{"Open the template at the line in the message.", "Compare the field's name with the Go struct. A template sees only names with a capital letter.", "Put {{with}} or {{if}} around a value that may be nil."},
	}},
	{`no route is named`, Fix{
		Title:    "A route name doesn't exist",
		Cause:    "A link or redirect uses the name of a route that isn't registered.",
		Steps:    []string{"Find the name in the list of routes.", "Correct the name in the code or view, or give the route that name with Name."},
		Commands: []string{"laravel route:list"},
	}},
	{`urls: invalid signature|signed URL has expired`, Fix{
		Title: "A signed link was refused",
		Cause: "The link is too old, or its address was changed on the way.",
		Steps: []string{"Send a new link.", "If new links fail too, check that APP_URL has the address and scheme that visitors use."},
	}},
	{`needs a session|inside the StartSession`, Fix{
		Title: "The route has no session",
		Cause: "The code uses the session or the login, but the route lacks the web middleware.",
		Steps: []string{"Move the route to the web routes, or add the web middleware to its group.", "For an API, use a login that needs no session, such as tokens."},
	}},
	{`isn't a job the application knows`, Fix{
		Title:    "A job isn't registered",
		Cause:    "The queue holds a job whose type isn't in the list of the application's jobs.",
		Steps:    []string{"Add the job to Options.Jobs, as the message says.", "Restart the workers, so that they run the new build.", "Retry the failed jobs."},
		Commands: []string{"laravel queue:restart", "laravel queue:retry all"},
	}},

	// Databases.
	{`no such table|relation "[^"]+" does not exist|SQLSTATE 42P01|Table '[^']+' doesn't exist|Error 1146`, Fix{
		Title:    "A table is missing",
		Cause:    "The code uses a table that this database doesn't have. Usually a migration hasn't run, or the application uses another database than you think.",
		Steps:    []string{"See which migrations are pending.", "Run them.", "If none is pending, compare the table's name with the migration, and DATABASE_URL with the database that has the table."},
		Commands: []string{"laravel migrate:status", "laravel migrate"},
	}},
	{`has no column .* in a db tag`, Fix{
		Title: "The struct lacks a column of the query",
		Cause: "The query returns a column that has no field in the Go struct.",
		Steps: []string{"Add the field, or name the column in its db tag, as the message says.", "Or choose only the columns that the struct has."},
	}},
	{`no such column|has no column|column .* does not exist|SQLSTATE 42703|Unknown column|Error 1054`, Fix{
		Title:    "A column is missing",
		Cause:    "The code uses a column that the table doesn't have. Usually a migration hasn't run, or the name is misspelled.",
		Steps:    []string{"Run the pending migrations.", "If none is pending, compare the column's name with the migration.", "Write a migration if the column is new."},
		Commands: []string{"laravel migrate:status", "laravel migrate"},
	}},
	{`holds NULL|converting NULL to|cannot scan NULL`, Fix{
		Title: "An empty value has no place in the struct",
		Cause: "The column holds NULL, but the type of the Go field can't be empty.",
		Steps: []string{"Make the field a pointer, such as *string, and handle nil.", "Or fill the empty rows in a migration, and make the column NOT NULL."},
	}},
	{`password authentication failed|SQLSTATE 28P01|Access denied for user|Error 1045`, Fix{
		Title: "The database refused the login",
		Cause: "The user or password in DATABASE_URL is wrong, or the user may not connect from this computer.",
		Steps: []string{"Try the same user and password with a database client.", "Correct DATABASE_URL. Write special characters of the password as in an address, such as %40 for @.", "Restart the application."},
	}},
	{`database "[^"]+" does not exist|SQLSTATE 3D000|Unknown database|Error 1049`, Fix{
		Title:    "The database doesn't exist",
		Cause:    "The server answers, but it has no database with the name in DATABASE_URL.",
		Steps:    []string{"Check the name in DATABASE_URL.", "If it's right, create the database. The command below creates it and runs the migrations."},
		Commands: []string{"laravel migrate --force"},
	}},
	{`too many (clients|connections)|remaining connection slots|SQLSTATE 53300|Error 1040`, Fix{
		Title: "The database has no free connection",
		Cause: "All instances of the application and its workers together open more connections than the server allows.",
		Steps: []string{"Multiply DB_MAX_CONNECTIONS by the number of running instances, and keep the result below the server's limit.", "Look for rows or transactions that the code leaves open.", "With many instances, put a pooler such as PgBouncer in front of the database."},
	}},
	{`SQLSTATE 57P0\d|database system is (starting up|shutting down|in recovery)`, Fix{
		Title: "The database server restarted",
		Cause: "The server was stopping or starting when the query came.",
		Steps: []string{"If this happened once, during a restart or an update, nothing needs to be done.", "If it repeats, read the database server's own log. It may lack memory or disk space."},
	}},
	{`database is locked|SQLITE_BUSY`, Fix{
		Title: "SQLite is busy",
		Cause: "SQLite lets one connection write at a time, and another one held it too long.",
		Steps: []string{"Keep transactions short. Don't call other services inside one.", "Close other programs that have the database file open.", "If many requests write at once, move to PostgreSQL or MySQL."},
	}},
	{`unable to open database file|SQLITE_CANTOPEN`, Fix{
		Title: "The SQLite file can't be opened",
		Cause: "Its folder doesn't exist, or the application may not write there.",
		Steps: []string{"Check the path in DATABASE_URL. A relative path starts at the folder the application runs in.", "Create the folder, and let the application's user write to it."},
	}},
	{`UNIQUE constraint failed|duplicate key value|SQLSTATE 23505|Duplicate entry|Error 1062`, Fix{
		Title: "The value exists already",
		Cause: "The code saved a value that must be unique, and another row has it. Often a form doesn't check the value, or it was sent twice.",
		Steps: []string{"Add a unique rule to the form's validation, so that people see a message instead of an error page.", "For imports and jobs that may run twice, update the row that exists instead of inserting another.", "Look at the row that has the value. It may be left over from a test."},
	}},
	{`FOREIGN KEY constraint|SQLSTATE 23503|Error 145[12]`, Fix{
		Title: "The related row is missing or still in use",
		Cause: "A row refers to another one that doesn't exist, or the code deleted a row that others still refer to.",
		Steps: []string{"When saving, check that the related row exists, or create it first.", "When deleting, delete or move the related rows first, or say in the migration what happens to them."},
	}},
	{`NOT NULL constraint failed|violates not-null|SQLSTATE 23502|cannot be null|Error 1048|doesn't have a default value|Error 1364`, Fix{
		Title: "A required column got no value",
		Cause: "The code saved a row without a value for a column that can't be empty.",
		Steps: []string{"Find the column in the message, and set it before saving.", "If it comes from a form, make the field required in the validation.", "If it may be empty, make the column nullable or give it a default in a migration."},
	}},
	{`SQLSTATE 22\w{3}|invalid input syntax|Incorrect \w+ value|Error 1366|value too long|Data too long|Error 1406|CHECK constraint|SQLSTATE 23514`, Fix{
		Title: "The value doesn't fit the column",
		Cause: "The value has another type than the column, is too long, or breaks a check of the table.",
		Steps: []string{"Compare the value with the column's type in the migration.", "Check the type and the length in the form's validation.", "If the value is right, change the column in a migration."},
	}},
	{`deadlock detected|Deadlock found|SQLSTATE 40\w{3}|Error 1213|Lock wait timeout|Error 1205|could not serialize`, Fix{
		Title: "Two transactions blocked each other",
		Cause: "They changed the same rows in a different order, or one held its locks too long. The database ended one of them.",
		Steps: []string{"Run the whole transaction again when this happens.", "Change rows in the same order everywhere, such as by ID.", "Keep transactions short, without calls to other services."},
	}},
	{`transaction that has ended|transaction has already been committed`, Fix{
		Title: "A query ran after its transaction",
		Cause: "The code kept the transaction and used it once it was over, often in a goroutine.",
		Steps: []string{"Use the transaction's context only inside its function.", "Start goroutines after the transaction, with the outer context."},
	}},
	{`In was given an empty slice`, Fix{
		Title: "A query got an empty list",
		Cause: "The code asks for rows whose value is in a list, and the list has no items.",
		Steps: []string{"Check the length of the list before the query, and skip the query when it is empty."},
	}},
	{`SQL logic error: near|SQLSTATE 42601|Error 1064|error in your SQL syntax`, Fix{
		Title: "The SQL has a mistake",
		Cause: "The database can't read the statement. Often a name is a reserved word, or the SQL was written for another database.",
		Steps: []string{"Look at the statement near the word that the database names.", "Quote reserved words, or rename the column.", "Pass values as parameters. Don't put them into the text of the SQL."},
	}},
	{`:(5432|3306)\b.*(refused|timeout|timed out|no such host)|failed to connect to .*(refused|timeout|no such host)`, Fix{
		Title: "The database server doesn't answer",
		Cause: "The server in DATABASE_URL isn't running, or a firewall or a wrong host or port is in the way.",
		Steps: []string{"Check that the database server is running.", "Compare the host and port in DATABASE_URL with the server's.", "In a container, use the name of the database's service, not 127.0.0.1."},
	}},

	// Other services.
	{`(\bredis|:6379\b).*(refused|timeout|no such host|reset|EOF)|\bNOAUTH\b|\bWRONGPASS\b`, Fix{
		Title: "Redis doesn't answer",
		Cause: "The Redis server isn't running, its address is wrong, or it refused the password.",
		Steps: []string{"Check that Redis is running, such as with redis-cli ping.", "Compare the host, port and password in .env with the server's.", "Without Redis, choose other stores for the cache, the sessions and the queue."},
	}},
	{`mailer failed|\bsmtp\b|\bmail: |:(25|465|587|1025|2525)\b.*refused`, Fix{
		Title: "A mail couldn't be sent",
		Cause: "The mail server refused the login or the message, or it doesn't answer.",
		Steps: []string{"Compare the MAIL_ settings in .env with those of your mail provider.", "Check that the provider allows the sender's address.", "Send mail from the queue, so that a failure is tried again and doesn't stop the request."},
	}},
	{`\b(stripe|paypal|sslcommerz|bkash|nagad)\b`, Fix{
		Title: "A payment service reported a problem",
		Cause: "The call to the payment service failed, or the service refused it.",
		Steps: []string{"Look the payment up in the service's dashboard first. It may have been made.", "Check that the keys belong to the right mode, test or live.", "Before you try again, make sure that a second call can't charge twice."},
	}},
	{`too many requests|rate limit|status(?: code)?:? 429`, Fix{
		Title: "A service limits the calls",
		Cause: "The application sent more requests than the service allows.",
		Steps: []string{"Wait as long as the service's Retry-After header says.", "Keep answers in the cache, and send the calls from a queue with few workers."},
	}},

	// Panics.
	{`nil pointer dereference|invalid memory address`, Fix{
		Title: "The code used a value that is nil",
		Cause: "A pointer, such as a row that wasn't found or a relationship that wasn't loaded, is nil, and the code read a field of it.",
		Steps: []string{"Open the file and line shown with the issue, and find the pointer there.", "Check the error of the call that returned it before you use the value.", "Check for nil where the value may be missing, or load the relationship in the query."},
	}},
	{`assignment to entry in nil map`, Fix{
		Title: "The code wrote to a map that doesn't exist",
		Cause: "The map was declared, but never created.",
		Steps: []string{"Create it first, such as m := map[string]int{}.", "If it's a field of a struct, create it where the struct is made."},
	}},
	{`index out of range|slice bounds out of range`, Fix{
		Title: "The code read past the end of a list",
		Cause: "The list has fewer items than the code expects. Often it is empty.",
		Steps: []string{"Open the file and line shown with the issue.", "Check the length with len before you read an item."},
	}},
	{`interface conversion`, Fix{
		Title: "A value has another type than expected",
		Cause: "The code turned an interface value into a type that it doesn't have.",
		Steps: []string{"Use the form with two results, value, ok := x.(T), and handle the case that ok is false."},
	}},
	{`integer divide by zero`, Fix{
		Title: "The code divided by zero",
		Cause: "The number that the code divides by was 0, such as the count of an empty list.",
		Steps: []string{"Check for 0 before you divide, and choose what the result means then."},
	}},
	{`concurrent map`, Fix{
		Title:    "Two goroutines used one map at once",
		Cause:    "Requests run at the same time. A map that they share isn't safe without a lock, and Go then stops the whole application.",
		Steps:    []string{"Protect the map with sync.RWMutex, or use sync.Map or the cache.", "Find other places like it with the race detector."},
		Commands: []string{"go test -race ./..."},
	}},
	{`closed channel|all goroutines are asleep`, Fix{
		Title: "Goroutines don't work together",
		Cause: "The code used a channel after it was closed, or all goroutines wait for each other.",
		Steps: []string{"Let only the sender close a channel, and only once.", "Use sync.WaitGroup to wait for goroutines."},
	}},
	{`stack overflow|goroutine stack exceeds`, Fix{
		Title: "A function calls itself without end",
		Cause: "Functions call each other in a circle until the memory for calls is used up.",
		Steps: []string{"Look in the stack for the functions that repeat.", "Add the condition that ends the calls. A String or MarshalJSON method that prints its own value is a common case."},
	}},
	{`out of memory|cannot allocate memory`, Fix{
		Title: "The memory is used up",
		Cause: "The application or another program needs more memory than the server has.",
		Steps: []string{"Read large tables and files in parts, not all at once.", "Run fewer workers on the server, or give it more memory."},
	}},

	// The network and files.
	{`address already in use|Only one usage of each socket address`, Fix{
		Title:    "The port is taken",
		Cause:    "Another program, often an earlier start of the application, listens on the same port.",
		Steps:    []string{"Stop the other program, or choose another port."},
		Commands: []string{"laravel serve --port 8081"},
	}},
	{`no such host|server misbehaving`, Fix{
		Title: "A host name can't be found",
		Cause: "The name in an address is misspelled, or the server can't reach its DNS.",
		Steps: []string{"Compare the host in the message with the settings in .env.", "Look the name up from the same server, such as with nslookup."},
	}},
	{`x509:|\btls: |certificate (has expired|signed by|is not)`, Fix{
		Title: "The secure connection failed",
		Cause: "The other server's certificate has expired, belongs to another name, or comes from an authority that this server doesn't know.",
		Steps: []string{"Open the address in a browser and look at its certificate.", "Install the system's package of certificate authorities, often ca-certificates. Small container images lack it.", "Check this server's clock.", "Don't turn the check off. It protects the data on its way."},
	}},
	{`deadline exceeded|Client\.Timeout|i/o timeout|handshake timeout|timed out|took longer than`, Fix{
		Title: "Something took too long",
		Cause: "A query, another service or the route itself didn't finish in the time it has.",
		Steps: []string{"Find what is slow. The SQL or the address in the message tells.", "For SQL, look at its plan with EXPLAIN, and add an index for the columns it filters by.", "Move long work from the request to a job.", "Raise the time limit only when the work really needs it."},
	}},
	{`connection refused|actively refused`, Fix{
		Title: "A service doesn't accept connections",
		Cause: "No program listens at the address in the message. The service is stopped, or the host or port is wrong.",
		Steps: []string{"Check that the service is running.", "Compare the host and port with the settings in .env.", "In a container, use the name of the service, not 127.0.0.1."},
	}},
	{`context canceled|broken pipe|connection reset|forcibly closed|unexpected EOF`, Fix{
		Title: "The other side closed the connection",
		Cause: "The visitor left the page before it was done, or another service ended the connection.",
		Steps: []string{"A few of these are normal and need nothing.", "If one page has many, it's probably slow. Find out why, or move the work to a job."},
	}},
	{`no space left on device|not enough space on the disk`, Fix{
		Title: "The disk is full",
		Cause: "The application can't write logs, uploads or data any more.",
		Steps: []string{"Free space now. Old logs, backups and builds are the usual cause.", "Keep fewer days of logs with LOG_DAILY_DAYS.", "Set up a warning before the disk is full again."},
	}},
	{`permission denied|Access is denied|operation not permitted|read-only file system`, Fix{
		Title: "The application may not use a file",
		Cause: "The user that runs the application lacks the right to read or write the path in the message.",
		Steps: []string{"Find out which user runs the application.", "Give that user the right to the path, and not to more. Don't open the folder to everyone."},
	}},
	{`executable file not found`, Fix{
		Title: "A program isn't installed",
		Cause: "The code starts a program that this server doesn't have, or that isn't in its PATH.",
		Steps: []string{"Install the program on the server, or add it to the container image.", "Or use its full path in the code."},
	}},
	{`too many open files`, Fix{
		Title: "Too many files are open",
		Cause: "The code opens files or connections and doesn't close them, or the server's limit is low.",
		Steps: []string{"Look for files, rows and response bodies that the code doesn't close.", "Raise the limit of open files for the service."},
	}},
	{`no such file or directory|cannot find the (file|path)|file does not exist`, Fix{
		Title: "A file is missing",
		Cause: "The path in the message doesn't exist on this server.",
		Steps: []string{"Check the path. A relative path starts at the folder the application runs in.", "Make sure that the deployment copies the file.", "If the file may be missing, handle that case in the code."},
	}},

	// Data and settings.
	{`invalid character .* looking for|unexpected end of JSON|cannot unmarshal`, Fix{
		Title: "The JSON isn't what the code expects",
		Cause: "The text isn't JSON, or a field has another type than in the Go struct. Services often send an HTML page when they fail.",
		Steps: []string{"Check the status of the answer before you read its body.", "Log the first part of the body, without secrets, to see what came.", "Compare the struct's fields with the answer."},
	}},
	{`strconv\.\w+: parsing`, Fix{
		Title: "A text isn't a number",
		Cause: "The code turned a text, often from an address or a form, into a number, but it has other characters.",
		Steps: []string{"Check the value in the validation first.", "Answer with 404 or 422 instead of returning the error."},
	}},
	{`more than its \d+ Tries|run out of its RetryFor|run past its RetryFor`, Fix{
		Title:    "A job used up its attempts",
		Cause:    "The job failed or was interrupted each time, so the queue gave up.",
		Steps:    []string{"Search the log for the job's name. An earlier entry may have the reason.", "Fix it. If a worker stopped while the job ran, give the job more time.", "Retry the failed jobs."},
		Commands: []string{"laravel queue:failed", "laravel queue:retry all"},
	}},
	{`reservation (couldn't be renewed|lapsed)|worker running this job stopped|after its reservation`, Fix{
		Title: "A worker lost its job",
		Cause: "The worker stopped or couldn't reach the queue, so another worker may run the same job again.",
		Steps: []string{"Make the job safe to run twice.", "Check whether the system stopped the worker, such as for a lack of memory.", "Give workers time to finish when you deploy."},
	}},
	{`job failed and will be retried`, Fix{
		Title:    "A job failed and will run again",
		Cause:    "The queue tries the job again by itself. If all attempts fail, the log has an error too.",
		Steps:    []string{"Read the reason at the end of the message.", "If it repeats, fix the cause, and then retry the failed jobs."},
		Commands: []string{"laravel queue:failed"},
	}},
	{`slow query`, Fix{
		Title: "A query is slow",
		Cause: "The database needs long for the statement, usually because it reads the whole table.",
		Steps: []string{"Look at the query's plan with EXPLAIN.", "Add an index for the columns it filters and sorts by.", "Select fewer rows, and load relationships in one query."},
	}},
	{`which isn't (a|an|in) |\b(laravel|config): .*is (required|set to)|there is no .*connection named`, Fix{
		Title: "A setting is wrong",
		Cause: "A value in .env or config names something that doesn't exist, or it is missing.",
		Steps: []string{"Correct the setting that the message names.", "Restart the application, because it reads .env when it starts."},
	}},
	{`^(panic|fatal error): `, Fix{
		Title: "The code panicked",
		Cause: "The code stopped with panic instead of returning an error.",
		Steps: []string{"Open the file and line shown with the issue.", "Return an error there, and let the caller decide what to do."},
	}},
})

// suggestion is a rule that isn't compiled yet.
type suggestion struct {
	pattern string
	fix     Fix
}

func compile(suggestions []suggestion) []rule {
	rules := make([]rule, len(suggestions))
	for i, s := range suggestions {
		r, err := newRule(s.pattern, s.fix)
		if err != nil {
			panic(err)
		}
		rules[i] = r
	}

	return rules
}
