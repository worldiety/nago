---
title: Scheduler Management
---

Scheduler Management runs background jobs: once after startup, repeatedly, at a time of day on chosen days or only
on demand. Each job is declared in code. Administrators see its state, statistics, the last runs with their logs,
start or stop it and change its schedule. A durable job keeps its plan over restarts and catches up a run it
missed.

![Scheduler](scheduler.webp)

## Enable

```go
import cfgscheduler "go.wdy.de/nago/application/scheduler/cfg"

schedulers := std.Must(cfgscheduler.Enable(cfg)) // cfgscheduler.SchedulerManagement
```

`cfgscheduler.SchedulerManagement` has the fields `UseCases scheduler.UseCases` and `Pages uischeduler.Pages`
with the path `SchedulerDashboard`.

## Declare a job

```go
option.MustZero(schedulers.UseCases.Configure(user.SU(), scheduler.Options{
	ID:          "my.app.cleanup",
	Name:        "Cleanup",
	Description: "Removes expired entries.",
	Kind:        scheduler.Schedule,
	Defaults:    scheduler.Settings{PauseTime: time.Hour},
	Runner: func(ctx context.Context) error {
		scheduler.LoggerFrom(ctx).Info("cleaning up")
		return nil
	},
}))
```

| Kind       | Runs                                                                                          |
|------------|-----------------------------------------------------------------------------------------------|
| `OneShot`  | once, `StartDelay` after startup                                                              |
| `Schedule` | repeatedly, with `PauseTime` between runs                                                     |
| `Cron`     | at `CronHour:CronMinute` in the zone of the job, every day or on the chosen days; with `PauseTime`, repeatedly from then on |
| `Manual`   | only when started by hand, with `ExecuteNow` or with `StartByMessage`                         |

Besides `ID`, `Name`, `Description`, `Kind`, `Defaults` and `Runner`, `scheduler.Options` has the fields:

| Field      | Meaning                                                                                       |
|------------|-----------------------------------------------------------------------------------------------|
| `Actions`  | custom buttons in the menu of the job page                                                    |
| `Location` | the zone of the cron time, of the day which numbers the runs and of the times on the job page; nil means the zone of the server |
| `Durable`  | keeps the plan over restarts, see [Durable plans](#durable-plans)                             |
| `Quiet`    | keeps the log entries of the runs out of the server log, and nago writes no entries of its own into the run logs; a run whose log cannot be written fails with `scheduler.ErrLogNotWritable` |

## Settings

`Defaults` are the initial settings. Administrators can override them on the job page, and the overrides are
persisted. A change applies at once.

| Setting         | Meaning                                                                                |
|-----------------|----------------------------------------------------------------------------------------|
| `StartDelay`    | delay after startup                                                                    |
| `PauseTime`     | pause between two runs                                                                 |
| `Disabled`      | no automatic runs                                                                      |
| `CronHour`, `CronMinute` | the time of a `Cron` job                                                      |
| `CronWeekdays`  | the weekdays of a `Cron` job, e.g. `time.Monday`; empty means every day                |
| `CronMonthDays` | the days of the month of a `Cron` job, 1 to 31 or `scheduler.LastDayOfMonth`; a month without such a day is skipped |
| `CatchUp`       | a durable job runs once after the start, if at least one due passed while the application was not running |
| `KeepRunLogs`   | how many run logs are kept; 0 means 5 (`scheduler.KeepRunLogs`)                         |
| `KeepRuns`      | how many ended runs are kept; 0 means all of the last 30 days. The oldest ones are deleted with their logs after each run. Use it for a job which runs often. The statistics of 24 hours count only the runs which are kept |

The form of the job page shows the settings up to `CronMinute`; set the others in `Defaults`. `Configure`,
`Reconfigure` and `UpdateSettings` refuse a plan which combines weekdays with days of the month, has a day
outside of 1 to 31, combines weekdays or days of the month with a pause time, or catches up without `Durable`.

The cron time is a wall clock time. It stays the same on days when daylight saving time begins or ends. A time
which does not exist on such a day moves like with `time.Date`, e.g. 02:30 to 03:30; a time which exists twice
runs once.

This job runs on the first of every month at 06:00 in Berlin:

```go
berlin, _ := time.LoadLocation("Europe/Berlin")

option.MustZero(schedulers.UseCases.Configure(user.SU(), scheduler.Options{
	ID:          "my.app.report",
	Name:        "Monthly report",
	Description: "Sends the report of the past month.",
	Kind:        scheduler.Cron,
	Location:    berlin,
	Durable:     true,
	Defaults: scheduler.Settings{
		CronHour:      6,
		CronMonthDays: []int{1},
		CatchUp:       true,
	},
	Runner: func(ctx context.Context) error {
		info, _ := scheduler.RunInfoFrom(ctx)
		scheduler.LoggerFrom(ctx).Info("sending report", "due", info.Due, "trigger", info.Trigger)
		return nil
	},
}))
```

## Durable plans

A job with `Durable` keeps its plan in the store of the runs: the latest handled due, the end of the latest run,
a reference time and whether it is paused. It must be of kind `Schedule`, `Manual` or `Cron` without a pause time.

- A `Schedule` job starts its next run the pause time after the end of the previous run or after its reference,
  whichever is later. A `Cron` job runs at its next cron time.
- Neither the start of the application nor `Configure`, a resume or a changed plan starts a run, except a catch
  up with `CatchUp`. A catch up runs once, however many dues passed.
- A run which has no end when the job is configured, e.g. after a crash, ends as cancelled by `Neustart`
  (`scheduler.CanceledByRestart`). A run which is in progress when the application stops ends the same way.
- A paused job stays paused over a restart.

The [SCIM](../scim_management/) module, for example, deletes due accounts with a durable `Cron` job at 03:00 which
catches up.

## Runs and logs

The runner learns about its run from `scheduler.RunInfoFrom(ctx)`: the due, the trigger (`TriggerPlan`,
`TriggerCatchUp`, `TriggerManual` or `TriggerMessage`) and, for a manual run, the name of the person who started it.
A due which falls into a run in progress is omitted.

Log with the logger from `scheduler.LoggerFrom(ctx)`. Each run keeps its own log file. The logs of the last
`KeepRunLogs` runs are kept, the statistics of the runs for 30 days (`scheduler.RunRetention`), but at most the last
`KeepRuns` ones. Older runs are deleted also when the job does not run any more. Runs are numbered per day in the
zone of the job.

## Use cases

| Use case             | Description                                                    |
|----------------------|----------------------------------------------------------------|
| `Configure`          | Declares a job.                                                |
| `Reconfigure`        | Replaces the options of a job, cancels a run in progress and keeps its settings. |
| `Remove`             | Stops a job and removes it with its settings.                  |
| `ListSchedulers`     | Lists all jobs.                                                |
| `Status`             | State, last and next run, last error, statistics of 24 hours and whether the job is paused. |
| `ExecuteNow`         | Runs a job immediately and waits until the run ends.           |
| `Start`, `Stop`      | Start or stop a job until the next restart.                    |
| `FindSettingsByID`, `UpdateSettings`, `DeleteSettingsByID` | Read, change or reset the settings of a job. |
| `ListRuns`           | Lists the runs of a job, newest first.                         |
| `ListRunsPage`       | Lists a page of the runs of a job, newest first, and counts all its runs. |
| `ViewLogs`           | Shows the log of the current run.                              |
| `ViewRunLog`         | Shows a page of the log of a past run.                         |

## Your own manager

An application which manages jobs of its own, e.g. one job per tenant, creates its own `scheduler.Manager` with
`scheduler.NewManagerWith(ctx, scheduler.ManagerOptions{...})`. The options take the repositories of the settings
and the runs, the directory of the log files and a `scheduler.Clock`, which tests replace to control the time.
Besides the methods behind the use cases, the manager offers:

| Method                 | Description                                                                         |
|------------------------|-------------------------------------------------------------------------------------|
| `StartNow(id, by)`     | Starts a manual run without waiting; `scheduler.ErrRunning` while a run is in progress. Works also for a paused or stopped job. |
| `StartByMessage(id)`   | Starts a run because of something the application observes, e.g. a new message in a store, without waiting; `scheduler.ErrRunning` while a run is in progress, `scheduler.ErrPaused` for a paused, stopped or disabled job. When `Pause` or `Stop` returns, such a run has begun or never begins. |
| `CancelRun(id, by)`    | Cancels only the run in progress; `scheduler.ErrNotRunning` without one. The plan stays. |
| `Pause(id)`, `Resume(id)` | Omits every due until the resume. A resume does not start a run.                  |
| `Update(opts)`         | Replaces the options without cancelling a run in progress. A changed plan applies from the next due on. |
| `SetReference(id, t)`  | Moves the reference of the plan, e.g. after the restore of a backup.               |
| `PurgeRuns(id)`        | Deletes all runs, logs and the plan state of a job, also of a removed one.          |
| `RunsPage(id, offset, limit)` | Reads a page of the runs.                                                    |

The manager of `cfgscheduler.Enable` is reachable only through its use cases.

## Permissions

| Permission                             | Allows to                    |
|----------------------------------------|------------------------------|
| `nago.scheduler.configure`             | declare and reconfigure jobs |
| `nago.scheduler.remove`                | remove jobs                  |
| `nago.scheduler.listall`               | list jobs                    |
| `nago.scheduler.status`                | view state and runs          |
| `nago.scheduler.viewlogs`              | view logs                    |
| `nago.scheduler.executenow`            | run jobs immediately         |
| `nago.scheduler.start`                 | start jobs                   |
| `nago.scheduler.stop`                  | stop jobs                    |
| `nago.scheduler.settings.find_by_id`   | view settings                |
| `nago.scheduler.settings_update`       | change settings              |
| `nago.scheduler.settings.delete_by_id` | reset settings               |

## UI

The admin center shows a card per job in the group *Hintergrundprozesse*. It opens
`admin/scheduler/overview?id=<job id>`: the next run, the last start, the last end and the errors of 24 hours, the
last runs in pages of 10, the configuration and the log of the selected run, which you filter by level and text.
All times are shown in the zone of the job, and a cron time names its zone. Below 768 px, the runs and the log are
stacked rows instead of tables.

The page builds on `uischeduler.Dashboard`, which you can embed into a page of your own. It has no head and no
buttons, so that you add your own:

```go
uc := schedulers.UseCases
id := scheduler.ID("my.app.report")

return uischeduler.Dashboard(wnd, uischeduler.DashboardModel{
	Status: func() (scheduler.StatusResult, error) {
		return uc.Status(wnd.Subject(), id)
	},
	Runs: func(offset, limit int) ([]scheduler.Run, int, error) {
		return uc.ListRunsPage(wnd.Subject(), id, offset, limit)
	},
	RunLog: func(run scheduler.RunID, q scheduler.LogQuery) (scheduler.LogPage, error) {
		return uc.ViewRunLog(wnd.Subject(), id, run, q)
	},
})
```

`DashboardModel` also takes the zone of the times (`Location`), the content of the card *Konfiguration*
(`Config`) and hints above the statistics (`Hints`).

## Related

- [Tutorial: scheduler](/docs/examples/tutorial-61-scheduler/)
- [Tutorial: service](/docs/examples/tutorial-42-service/)
