package scheduling_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/console"
	"go.laravel.com/laraveltest"
	"go.laravel.com/process"
	"go.laravel.com/processtest"
	"go.laravel.com/schedule"

	admin "github.com/super-admin-org/super-admin-go"
	"github.com/super-admin-org/super-admin-go/extensions/scheduling"
	"github.com/super-admin-org/super-admin-go/internal/paneltest"
)

const path = "/admin/scheduling"

type backup struct{}

func (backup) Name() string        { return "backup:run" }
func (backup) Description() string { return "Back up" }
func (backup) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "target", Description: "Where to"}}
}
func (backup) Run(_ context.Context, out *console.Console) error {
	out.Info("Backed up.")

	return nil
}

func tasks(_ context.Context, s *schedule.Schedule) {
	s.Command("backup:run 'the moon'").EveryMinute()
	s.Command("backup:run mars").WithoutOverlapping().OnOneRunner().DailyAt("02:30")
	s.Command("backup:run venus").Environments("production").Weekdays().At("08:00")
	s.Call("prune", func(context.Context) error { return errors.New("no <disk>") }).EveryMinute()
	s.Exec("node", "report.js").Hourly()
}

func openSchedule(t *testing.T, extension admin.Extension, env map[string]string) *laraveltest.Client {
	t.Helper()

	return paneltest.New(t, laravel.Options{Schedule: tasks, Commands: []laravel.Command{backup{}}}, env, extension)
}

// rowOf returns the part of the page about the task.
func rowOf(t *testing.T, client *laraveltest.Client, title string) string {
	t.Helper()

	body := string(client.Get(path).AssertOK().Body)
	for _, row := range strings.Split(body, "<tr>")[1:] {
		if strings.Contains(row, title) {
			return row
		}
	}
	t.Fatalf("the page has no task %q", title)

	return ""
}

func TestTheScheduleIsListed(t *testing.T) {
	client := openSchedule(t, scheduling.New(), map[string]string{"CACHE_STORE": "database"})

	client.Get(path).AssertOK().AssertTitle("Scheduling | Super Admin").
		AssertSee("backup:run 'the moon'").AssertSee("Every minute").
		AssertSee("30 2 * * *").AssertSee("Every day at 02:30").AssertSee("No overlap").AssertSee("One server").
		AssertSee("On weekdays at 08:00").AssertSee("Not in this environment").AssertSee("production").
		AssertSee("prune").AssertSee("node").AssertSee("Every hour").AssertSee("Not known").
		AssertDontSee("CACHE_STORE").AssertDontSee("Run this task now?")
	client.Post(path+"/run", url.Values{"task": {"x"}}).AssertNotFound()
}

func TestTheSchedulersRunsAreRemembered(t *testing.T) {
	client := openSchedule(t, scheduling.New(), nil)
	client.Get(path).AssertSee("CACHE_STORE")
	client.TravelTo(time.Date(2026, 12, 16, 5, 7, 0, 0, time.UTC))
	client.Command("schedule:run")

	if row := rowOf(t, client, "the moon"); !strings.Contains(row, ">OK<") || !strings.Contains(row, "by the scheduler") {
		t.Errorf("row = %s", row)
	}
	if row := rowOf(t, client, "prune"); !strings.Contains(row, ">Failed<") || !strings.Contains(row, "no &lt;disk&gt;") {
		t.Errorf("row = %s", row)
	}
	if row := rowOf(t, client, "mars"); !strings.Contains(row, "Not known") {
		t.Errorf("row = %s", row)
	}
}

var runKey = regexp.MustCompile(`name="task" value="([0-9a-f]+)"`)

func TestRunningATaskFromThePanel(t *testing.T) {
	client := openSchedule(t, scheduling.New().AllowRun(), nil)
	processes := processtest.New(client)
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var ran []string
	answer := processtest.Result{Output: "Sent to <the moon>\n"}
	processes.Respond("*", processtest.AnswerFunc(func(cmd *process.Command) processtest.Answer {
		ran = append([]string{cmd.Program}, cmd.Args...)

		return answer
	}))

	match := runKey.FindStringSubmatch(rowOf(t, client, "the moon"))
	if match == nil {
		t.Fatal("the task has no button")
	}
	for _, title := range []string{"mars", "venus", "prune", "node"} {
		if row := rowOf(t, client, title); runKey.MatchString(row) || !strings.Contains(row, "disabled") {
			t.Errorf("%s can run: %s", title, row)
		}
	}

	client.Post(path+"/run", url.Values{"task": {match[1]}}).AssertRedirect(path).AssertSee("Started backup:run")
	row := rowOf(t, client, "the moon")
	if want := []string{program, "backup:run", "--no-interaction", "the moon"}; strings.Join(ran, "|") != strings.Join(want, "|") {
		t.Errorf("ran %q, want %q", ran, want)
	}
	if !strings.Contains(row, ">OK<") || !strings.Contains(row, "by root") || !strings.Contains(row, "Sent to &lt;the moon&gt;") {
		t.Errorf("row = %s", row)
	}

	// The lock is free again, and a failure shows.
	answer = processtest.Result{ExitCode: 3, ErrorOutput: "No fuel"}
	client.Post(path+"/run", url.Values{"task": {match[1]}}).AssertRedirect(path).AssertSee("Started backup:run")
	if row := rowOf(t, client, "the moon"); !strings.Contains(row, ">Failed<") || !strings.Contains(row, "exit code 3") || !strings.Contains(row, "No fuel") {
		t.Errorf("row = %s", row)
	}
	client.Post(path+"/run", url.Values{"task": {"unknown"}}).AssertNotFound()
}

func TestATaskRunsOnceAtATime(t *testing.T) {
	client := openSchedule(t, scheduling.New().AllowRun(), nil)
	processes := processtest.New(client)
	key := runKey.FindStringSubmatch(rowOf(t, client, "the moon"))[1]

	// The test client waits for background work, so the lock stands for a run.
	lock := cache.Lock("super-admin:scheduling:"+key+":run", time.Minute)
	if ok, err := lock.Acquire(client.Context()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	run := map[string]any{"started": time.Now(), "by": "root", "running": true}
	if err := cache.Put(client.Context(), "super-admin:scheduling:"+key, run, time.Minute); err != nil {
		t.Fatal(err)
	}
	client.Post(path+"/run", url.Values{"task": {key}}).AssertRedirect(path).AssertSee("is already running.")
	if row := rowOf(t, client, "the moon"); !strings.Contains(row, ">Running<") || !strings.Contains(row, "by root") {
		t.Errorf("row = %s", row)
	}
	processes.AssertNothingRan()
}

func TestRunningNeedsAPermission(t *testing.T) {
	client := openSchedule(t, scheduling.New().AllowRun(), nil)
	processes := processtest.New(client)
	key := runKey.FindStringSubmatch(rowOf(t, client, "the moon"))[1]

	reader := paneltest.Editor(t, client, "GET:/scheduling")
	reader.Get(path).AssertOK().AssertDontSee("Run this task now?")
	reader.Post(path+"/run", url.Values{"task": {key}}).AssertForbidden()
	processes.AssertNothingRan()
}
