package remote

// PushKinds is the desktop SSE KINDS list. A kind missing here is stored
// on the PC and invisible on the phone until someone adds it to both.
var PushKinds = []string{
	"user_message",
	"agent_message",
	"reasoning",
	"reasoning_delta",
	"generation_started",
	"generation_completed",
	"generation_interrupted",
	"generation_recovered",
	"desktop_recovery",
	"delta",
	"turn",
	"spawned",
	"finished",
	"tool_call",
	"builtin_tool",
	"tool_result",
	"ocr_page",
	"image_generation",
	"ask_ready",
	"ask_recovered",
	"tool_delta",
	"tool_call_delta",
	"steer",
	"task_message",
	"steer_retracted",
	"steer_revised",
	"steer_preempted",
	"steer_consumed",
	"cleanup",
	"workers_retained",
	"progress",
	"memory_review",
	"max_iterations",
	"max_iterations_continued",
	"workers_collection_resumed",
	"worker_progress",
	"workers_collection_declined",
	"model_retry",
	"model_backoff",
	"title",
	"decision",
	"composer_prediction",
	"session_memory",
	"done",
	"error",
	"failure_continued",
	"resumed",
	"restart_preparing",
	"engine_restore",
	"engine_restart_checkpoint",
	"restart_ready",
	"restart_resumed",
	"user_stop_requested",
	"goal",
	"goal_progress",
	"goal_complete",
	"goal_continued",
	"goal_capped",
	"goal_idle",
	"goal_blocked",
	"goal_edited",
	"goal_resumed",
	"goal_session",
	"plan",
	"plan_updated",
	"plan_implemented",
	"plan_cancelled",
	"compacted",
	"usage",
	"rewound",
	"schedule",
	"schedule_fired",
	"schedule_skipped",
	"schedule_report",
	"schedule_cancelled",
	"message",
}

var pushKindSet = map[string]bool{}

func init() {
	for _, k := range PushKinds {
		pushKindSet[k] = true
	}
}

func shouldPush(kind string) bool {
	return pushKindSet[kind]
}
