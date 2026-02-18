package cron

import "time"

type ScheduleKind string

const (
	ScheduleAt    ScheduleKind = "at"
	ScheduleEvery ScheduleKind = "every"
	ScheduleCron  ScheduleKind = "cron"
)

type PayloadKind string

const (
	PayloadKindAgentTurn   PayloadKind = "agent_turn"
	PayloadKindMessage     PayloadKind = "message"
	PayloadKindExec        PayloadKind = "exec"
	PayloadKindStoneScript PayloadKind = "stone_script"
)

type CronSchedule struct {
	Kind    ScheduleKind `json:"kind"`
	AtMS    int64        `json:"at_ms,omitempty"`
	EveryMS int64        `json:"every_ms,omitempty"`
	Expr    string       `json:"expr,omitempty"`
	TZ      string       `json:"tz,omitempty"`
}

type CronPayload struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Deliver bool   `json:"deliver"`
	Channel string `json:"channel,omitempty"`
	To      string `json:"to,omitempty"`

	ExecCommand    string            `json:"exec_command,omitempty"`
	ExecArgs       []string          `json:"exec_args,omitempty"`
	ExecWorkingDir string            `json:"exec_working_dir,omitempty"`
	ExecTimeoutSec int               `json:"exec_timeout_sec,omitempty"`
	ExecEnv        map[string]string `json:"exec_env,omitempty"`

	StoneScript string   `json:"stone_script,omitempty"`
	StoneArgs   []string `json:"stone_args,omitempty"`
	StoneBin    string   `json:"stone_bin,omitempty"`
}

type CronJobState struct {
	NextRunAtMS int64  `json:"next_run_at_ms,omitempty"`
	LastRunAtMS int64  `json:"last_run_at_ms,omitempty"`
	LastStatus  string `json:"last_status,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

type CronJob struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Enabled        bool         `json:"enabled"`
	Schedule       CronSchedule `json:"schedule"`
	Payload        CronPayload  `json:"payload"`
	State          CronJobState `json:"state"`
	CreatedAtMS    int64        `json:"created_at_ms"`
	UpdatedAtMS    int64        `json:"updated_at_ms"`
	DeleteAfterRun bool         `json:"delete_after_run"`
}

type CronStore struct {
	Version int       `json:"version"`
	Jobs    []CronJob `json:"jobs"`
}

func nowMS() int64 {
	return time.Now().UnixMilli()
}
