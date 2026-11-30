package constant

type TaskPlatform string

const (
	TaskPlatformSuno          TaskPlatform = "suno"
	TaskPlatformMidjourney                 = "mj"
	TaskPlatformAsyncImage                 = "async_image"
	TaskPlatformUnifiedImage               = "unified_image"
	TaskPlatformGenerateImage              = "generate_image"
)

const (
	SunoActionMusic  = "MUSIC"
	SunoActionLyrics = "LYRICS"

	TaskActionGenerate          = "generate"
	TaskActionTextGenerate      = "textGenerate"
	TaskActionFirstTailGenerate = "firstTailGenerate"
	TaskActionReferenceGenerate = "referenceGenerate"
	TaskActionRemix             = "remixGenerate"
	TaskActionMotionControl     = "motionControl"
	TaskActionMotionControl30   = "motionControl30"
	TaskActionOmniVideo         = "omniVideo"
	TaskActionOmniVideo30       = "omniVideo30"
	TaskActionKling40Text       = "kling40Text"
	TaskActionKling40Image      = "kling40Image"
	TaskActionKling40Omni       = "kling40Omni"
	// Kling Image 4.0 on the unified task API: /image-generation/kling-4.0 and
	// /long-image-generation/kling-4.0, queried through /tasks like video.
	TaskActionKlingImage40     = "klingImage40"
	TaskActionKlingLongImage40 = "klingLongImage40"
	TaskActionVideoEdit        = "videoEdit"
	TaskActionVideoExtend      = "videoExtend"
	TaskActionImageToVideo     = "image_to_video"
	TaskActionTextToVideo      = "text_to_video"
	TaskActionFirstTailToVideo = "first_tail_to_video"
	TaskActionReferenceToVideo = "reference_to_video"
	TaskActionRemixCanonical   = "remix"
	// NOTE: When adding a new video task action here, you MUST also register it
	// in the frontend "is this a video task?" allowlists, or the Task Logs page
	// will silently show "-" instead of a "preview video" link even when the
	// task's result_url is present. The Task Logs details column reads
	// result_url directly from the tasks table (see relay.TaskModel2Dto ->
	// task.GetResultURL()); it does NOT read logs.other.video_url. Update:
	//   - web/default: VIDEO_TASK_ACTIONS in
	//     src/features/usage-logs/components/columns/task-logs-columns.tsx
	//     plus TASK_ACTIONS / TASK_ACTION_MAPPINGS in
	//     src/features/usage-logs/constants.ts
	//   - web/classic: TASK_ACTION_* in src/constants/common.constant.js and the
	//     isVideoTask check in
	//     src/components/table/task-logs/TaskLogsColumnDefs.jsx
)

// NormalizeTaskAction gives plugin hooks canonical action names while keeping
// persisted legacy task actions and their existing relay contracts intact.
func NormalizeTaskAction(action string) string {
	switch action {
	case TaskActionGenerate:
		return TaskActionImageToVideo
	case TaskActionTextGenerate:
		return TaskActionTextToVideo
	case TaskActionFirstTailGenerate:
		return TaskActionFirstTailToVideo
	case TaskActionReferenceGenerate:
		return TaskActionReferenceToVideo
	case TaskActionRemix:
		return TaskActionRemixCanonical
	default:
		return action
	}
}

// TaskPluginEnabled is the master switch for the whole task-plugin system. It
// defaults on as upstream does; the TaskPluginEnabled option overrides it, and
// production stores it explicitly.
var TaskPluginEnabled = true
