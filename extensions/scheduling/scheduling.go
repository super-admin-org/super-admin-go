// Package scheduling is an extension of Super Admin that lists the tasks of
// the application's schedule with their last runs. Install it in
// bootstrap/app.go and run admin:import:
//
//	admin.New(posts()).Extend(scheduling.New())
//
// The scheduler itself still needs "laravel schedule:run" every minute, or
// "laravel schedule:work".
package scheduling

import (
	"cmp"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/process"
	"go.laravel.com/routing"
	"go.laravel.com/schedule"
	"go.laravel.com/web"

	admin "github.com/super-admin-org/super-admin-go"
)

//go:embed views
var views embed.FS

const (
	// keepRuns is how long the last run of a task is known.
	keepRuns = 30 * 24 * time.Hour
	// runLimit is how long a run from the panel may take.
	runLimit = time.Hour
	// outputLimit is how many characters of a run's output are kept: its end.
	outputLimit = 4000
)

// Extension is the list of scheduled tasks. Create it with New.
type Extension struct {
	allowRun bool
}

// New returns the list of scheduled tasks.
func New() *Extension { return &Extension{} }

// AllowRun adds a button that runs a console command at once. Anyone with the
// extension's permission can then run the schedule's commands, so think twice
// about it in production.
func (e *Extension) AllowRun() *Extension {
	e.allowRun = true

	return e
}

// Name returns the extension's name.
func (*Extension) Name() string { return "scheduling" }

// Register adds the page, its menu item, its permission, and a listener that
// remembers the runs of the scheduler.
func (e *Extension) Register(panel *admin.Registrar) error {
	files, err := fs.Sub(views, "views")
	if err != nil {
		return err
	}
	cfg := panel.App().Config()
	t := &tasks{allowRun: e.allowRun, environment: string(cfg.App.Env), shared: cfg.Cache.Store != "memory" && cfg.Cache.Store != "discard"}

	panel.Describe("Scheduling", "Lists the scheduled tasks with their next and last runs.")
	panel.Menu("Scheduling", "icon-clock", "scheduling")
	panel.Permission("Scheduling", "ext.scheduling", "/scheduling", "/scheduling/*")
	panel.Manual("scheduling", admin.Manual{
		Title:   "Scheduling",
		English: "The tasks that the application runs on a schedule, with their last and next runs. They run while the command schedule:work runs on the server.",
		Bangla:  "অ্যাপ্লিকেশন নির্ধারিত সময়ে যে কাজগুলো চালায়, তাদের শেষ ও পরের রান সহ। সার্ভারে schedule:work কমান্ড চললে এগুলো চলে।",
		Steps: []admin.ManualStep{
			{Target: `[data-manual="tasks"]`, English: "Read when each task runs, in words and as a cron expression.", Bangla: "প্রতিটি কাজ কখন চলে, কথায় ও cron এক্সপ্রেশনে দেখুন।"},
			{Target: `[data-manual="run"]`, English: "Press Run to run a task now. Open Output in its row to see what it printed.", Bangla: "এখনই কোনো কাজ চালাতে Run চাপুন। কী প্রিন্ট করেছে দেখতে সেই সারির Output খুলুন।"},
		},
		Docs: "scheduling",
	})
	panel.Views(files)
	// Every package and the application add their tasks to the same schedule,
	// so it has all of them once the application has started.
	panel.App().Schedule(func(_ context.Context, s *schedule.Schedule) { t.schedule = s })
	panel.App().Listeners(laravel.Listen(remember))
	panel.Routes(func(route *routing.Router) {
		route.Get("/scheduling", t.index).Name("index")
		if e.allowRun {
			route.Post("/scheduling/run", t.run).Name("run")
		}
	})

	return nil
}

// tasks answers the requests.
type tasks struct {
	schedule    *schedule.Schedule
	allowRun    bool
	environment string
	// shared is whether the scheduler, which is a process of its own, writes
	// to the same cache as the panel.
	shared bool
}

// lastRun is what the cache keeps about a task.
type lastRun struct {
	// Started is in UTC.
	Started time.Time `json:"started"`
	// By is the admin who started the run, or "" for the scheduler.
	By       string `json:"by"`
	Running  bool   `json:"running"`
	Failed   bool   `json:"failed"`
	ExitCode int    `json:"exit_code"`
	// Milliseconds is how long it took.
	Milliseconds int64  `json:"milliseconds"`
	Error        string `json:"error"`
	Output       string `json:"output"`
}

// Took is the run's duration for the page.
func (l lastRun) Took() string {
	took := time.Duration(l.Milliseconds) * time.Millisecond
	if took < time.Second {
		return took.String()
	}

	return took.Round(100 * time.Millisecond).String()
}

// keyOf identifies a task between requests and processes. Two tasks that are
// the same in every way share it.
func keyOf(task schedule.TaskInfo) string {
	hash := sha256.New()
	fmt.Fprintf(hash, "%q %q %q %s", task.Name, task.CommandLine("laravel"), task.Expression, task.Repeat)

	return hex.EncodeToString(hash.Sum(nil))[:32]
}

func cacheKey(key string) string { return "super-admin:scheduling:" + key }

// remember keeps a run of the scheduler. An error would count as the task's
// failure, so it only goes to the log.
func remember(ctx context.Context, e schedule.TaskFinished) error {
	run := lastRun{
		Started: time.Now().Add(-e.Result.Duration).UTC(), Failed: !e.Result.Succeeded(),
		ExitCode: e.Result.ExitCode, Milliseconds: e.Result.Duration.Milliseconds(),
	}
	if e.Result.Err != nil {
		run.Error = ending(e.Result.Err.Error())
	}
	if err := cache.Put(ctx, cacheKey(keyOf(e.Result.Task)), run, keepRuns); err != nil {
		slog.WarnContext(ctx, "The panel can't remember the run of a scheduled task.", "error", err)
	}

	return nil
}

// row is a task on the page.
type row struct {
	Key string
	// Title is the task's name, and Command its command line when that
	// differs.
	Title      string
	Command    string
	Expression string
	Words      string
	Next       string
	In         string
	Flags      []string
	Last       *lastRun
	// Refusal is why the task can't be run from the panel, or "".
	Refusal string
}

func (t *tasks) index(r *web.Request) *web.Response {
	listed, err := t.list(r)
	if err != nil {
		return web.Fail(err)
	}
	rows := make([]row, len(listed))
	for i, task := range listed {
		if rows[i], err = t.row(r, task); err != nil {
			return web.Fail(err)
		}
	}

	return admin.Page(r, "Scheduling", admin.View{Name: "admin-ext-scheduling::index", Data: map[string]any{
		"Tasks": rows, "AllowRun": t.allowRun, "Shared": t.shared,
	}})
}

func (t *tasks) list(ctx context.Context) ([]schedule.Listed, error) {
	if t.schedule == nil {
		return nil, nil
	}

	return t.schedule.List(ctx, time.Now())
}

func (t *tasks) row(ctx context.Context, task schedule.Listed) (row, error) {
	out := row{
		Key: keyOf(task.TaskInfo), Title: task.Name, Expression: task.Expression,
		Words: describe(task.Expression, task.Repeat), Refusal: t.refusal(task),
	}
	if line := task.CommandLine(""); line != task.Name {
		out.Command = line
	}
	switch {
	case !t.runsHere(task):
		out.Next = "Not in this environment"
	case !task.Next.IsZero():
		out.Next, out.In = task.Next.UTC().Format("2006-01-02 15:04"), until(time.Until(task.Next))
	}

	if task.Locked {
		out.Flags = append(out.Flags, "Running")
	}
	if task.WithoutOverlapping {
		out.Flags = append(out.Flags, "No overlap")
	}
	if task.OnOneRunner {
		out.Flags = append(out.Flags, "One server")
	}
	if len(task.Environments) > 0 {
		out.Flags = append(out.Flags, strings.Join(task.Environments, ", "))
	}

	last, found, err := cache.Get[lastRun](ctx, cacheKey(out.Key))
	if found {
		out.Last = &last
	}

	return out, err
}

func (t *tasks) runsHere(task schedule.Listed) bool {
	return len(task.Environments) == 0 || slices.Contains(task.Environments, t.environment)
}

// refusal explains why the panel can't run the task, or returns "".
func (t *tasks) refusal(task schedule.Listed) string {
	switch {
	case !isCommand(task.TaskInfo):
		return "Only console commands run from here."
	case !t.runsHere(task):
		return "The task isn't for this environment."
	case task.WithoutOverlapping:
		// The framework keeps the lock to itself, so a run from the panel
		// could overlap with one of the scheduler.
		return "Only the scheduler can keep this task from overlapping."
	}

	return ""
}

// isCommand reports whether the task is a console command. The framework
// doesn't tell its kind, but writes the program before commands alone.
func isCommand(task schedule.TaskInfo) bool {
	return strings.HasPrefix(task.CommandLine("\x00"), "\x00 ")
}

// run starts a command in a process of its own, as the scheduler does.
func (t *tasks) run(r *web.Request) *web.Response {
	var form struct {
		Task string `json:"task"`
	}
	if err := r.BindInto(&form); err != nil {
		return web.Fail(err)
	}
	listed, err := t.list(r)
	if err != nil {
		return web.Fail(err)
	}
	i := slices.IndexFunc(listed, func(task schedule.Listed) bool { return keyOf(task.TaskInfo) == form.Task })
	if i < 0 {
		return web.Abort(http.StatusNotFound)
	}
	task := listed[i]
	answer := func(status string) *web.Response {
		return web.RedirectRoute("admin.scheduling.index").With("status", status)
	}
	if refusal := t.refusal(task); refusal != "" {
		return answer(refusal)
	}
	program, err := os.Executable()
	if err != nil {
		return web.Fail(err)
	}

	lock := cache.Lock(cacheKey(form.Task)+":run", runLimit+time.Minute)
	if ok, err := lock.Acquire(r); err != nil {
		return web.Fail(err)
	} else if !ok {
		return answer(task.Name + " is already running.")
	}
	run := lastRun{Started: time.Now().UTC(), Running: true, By: admin.CurrentUser(r).Username}
	if err := cache.Put(r, cacheKey(form.Task), run, runLimit+time.Minute); err != nil {
		_, _ = lock.Release(r)

		return web.Fail(err)
	}

	// The command may outlast the request, and goes on when the admin leaves.
	r.Background(func(ctx context.Context) error {
		args := append([]string{task.Command, "--no-interaction"}, task.Args...)
		result, err := process.Timeout(runLimit).Run(ctx, program, args...)
		run.Running, run.Milliseconds = false, time.Since(run.Started).Milliseconds()
		if result != nil {
			run.ExitCode, run.Failed = result.ExitCode, result.Failed()
			run.Output = ending(strings.TrimSpace(result.Output + "\n" + result.ErrorOutput))
		}
		if err != nil {
			run.Failed, run.Error = true, ending(err.Error())
			run.ExitCode = cmp.Or(run.ExitCode, -1)
		}

		// The run has ended, even when the server is stopping.
		ctx = context.WithoutCancel(ctx)
		if err := cache.Put(ctx, cacheKey(form.Task), run, keepRuns); err != nil {
			return err
		}
		_, err = lock.Release(ctx)

		return err
	})

	return answer("Started " + task.Name + ". Reload the page for its result.")
}

// ending returns the last characters of a long text.
func ending(text string) string {
	text = strings.ToValidUTF8(text, "�")
	if utf8.RuneCountInString(text) <= outputLimit {
		return text
	}
	runes := []rune(text)

	return "…" + string(runes[len(runes)-outputLimit:])
}
