// zh_texts.go holds the Chinese strings of the running-now and already-running lines
// (docs/design/scheduler-per-job.md, Decisions 5 and 8): string constants only, the one door of the English
// guard of cmd/ot. The English meaning of each is beside it, as the owner asked.
package job_console

const (
	// zhAlreadyRunningFmt: "already running, since HH:MM UTC".
	zhAlreadyRunningFmt = "已在运行，自 %[1]s UTC"
	// zhRanUsuallyFmt: "ran X minutes, usually Y minutes".
	zhRanUsuallyFmt = "跑了 %[1]d 分钟，平常 %[2]d 分钟"
	// zhRanNoHistoryFmt: "ran X minutes, no history" (the job has no usual yet).
	zhRanNoHistoryFmt = "跑了 %[1]d 分钟，没有历史"
	// zhDoneOfFmt: "done 12 / 40".
	zhDoneOfFmt = "已完成 %[1]d / %[2]d"
	// zhSlowNote: "slow, a notice only".
	zhSlowNote = "偏慢，仅提示"
	// zhBrokerSilent: "the gateway did not answer, the keys were not fetched; run it again once the gateway answers".
	zhBrokerSilent = "网关没有应答，未取得这些键；网关应答后可再次运行"
)

// The page title, sentence and gap texts.
const (
	// zhTitle: "Job console".
	zhTitle = "任务控制台"
	// zhSentence: "Run a job for one day; the scheduler does the work.".
	zhSentence = "为某一天运行一个任务，由调度器完成工作"
	// zhNothingProducedFmt: "Request N (job, day): nothing was produced.".
	zhNothingProducedFmt = "请求 %[1]d（%[2]s，%[3]s）：没有产出"
	// zhAllPresentFmt: "Request N (job, day): every key was already stored; nothing new was needed.".
	zhAllPresentFmt = "请求 %[1]d（%[2]s，%[3]s）：所有键都已存储，无需新增"
	// zhUnavailable: "The job requests cannot be read now.".
	zhUnavailable = "现在无法读取任务请求"
	// zhNoSuch: "No request has this id.".
	zhNoSuch = "没有请求使用这个编号"
)

// The marks beside the outcome of a key line.
const (
	// zhPresentNow: "the key is present now".
	zhPresentNow = "键现在已存在"
	// zhPresentMissing: "the key is missing".
	zhPresentMissing = "键缺失"
	// zhPresentNoValue: "marked no value".
	zhPresentNoValue = "已标记为无值"
)

// The Chinese names of the nine outcomes of a key line.
const (
	// zhOutAlreadyPresent: "already present".
	zhOutAlreadyPresent = "已存在"
	// zhOutWaiting: "waiting".
	zhOutWaiting = "等待中"
	// zhOutSkipped: "skipped".
	zhOutSkipped = "已跳过"
	// zhOutNotRun: "not run".
	zhOutNotRun = "未运行"
	// zhOutFailed: "failed".
	zhOutFailed = "失败"
	// zhOutPartial: "partial".
	zhOutPartial = "部分完成"
	// zhOutProduced: "produced".
	zhOutProduced = "已产出"
	// zhOutUnconfirmed: "unconfirmed".
	zhOutUnconfirmed = "未确认"
	// zhOutNothingFound: "nothing found".
	zhOutNothingFound = "未发现数据"
)

// The sentences of a key line.
const (
	// zhLineAlreadyPresent: "the key was present before this run".
	zhLineAlreadyPresent = "本次运行前键已存在"
	// zhLineConfirmedNoValue: "the source confirmed there is no value; not run".
	zhLineConfirmedNoValue = "数据源已确认没有值，本次未运行"
	// zhLineRunsAtSlot: "runs at its slot".
	zhLineRunsAtSlot = "到时段运行"
	// zhLineRunsAtFmt: "runs at HH:MM UTC".
	zhLineRunsAtFmt = "将在 %[1]s UTC 运行"
	// zhLineInProgress: "another run of this key is in progress".
	zhLineInProgress = "此键的另一次运行正在进行"
	// zhLineNotReached: "not reached".
	zhLineNotReached = "尚未轮到"

	// zhRerunFailedFmt: "the re-run failed: CODE".
	zhRerunFailedFmt = "重跑失败：%[1]s"
	// zhRerunNoValue: "the job answered no value (for example outside its slot); the key stays present".
	zhRerunNoValue = "任务答复无值（例如在时段之外），键仍然存在"
	// zhRerunUnknownFmt: "re-run returned N rows; the key was already present and the page cannot tell whether anything new was stored".
	zhRerunUnknownFmt = "重跑返回 %[1]d 行；键原本已存在，页面无法判断是否存入了新数据"
	// zhRerunStays: "the key stays present from an earlier run".
	zhRerunStays = "键沿用更早一次运行的结果，仍然存在"

	// zhRanCut: "the run was cut before it finished".
	zhRanCut = "运行在完成前被中断"
	// zhRanPartialFmt: "cut after U of R rows; counts shown".
	zhRanPartialFmt = "在 %[1]d / %[2]d 行后中断，已显示计数"
	// zhRanFailedFmt: "the job failed: CODE".
	zhRanFailedFmt = "任务失败：%[1]s"
	// zhRanReturnedFmt: "returned R rows".
	zhRanReturnedFmt = "返回 %[1]d 行"
	// zhRanNotMarkedFmt: "returned R rows but the key is not marked present".
	zhRanNotMarkedFmt = "返回 %[1]d 行，但键未标记为存在"
	// zhRanEmptyBefore: "nothing yet, the scheduler tries again".
	zhRanEmptyBefore = "暂时没有数据，调度器会再试"
	// zhRanNothing: "the job returned nothing".
	zhRanNothing = "任务没有返回数据"
	// zhRanNothingMarked: "the job returned nothing; marked no value".
	zhRanNothingMarked = "任务没有返回数据；已标记为无值"
)

// The request-level texts.
const (
	// zhStartedFmt: "started HH:MM UTC".
	zhStartedFmt = "开始于 %[1]s UTC"

	// zhRunningSinceFmt: "running since AT".
	zhRunningSinceFmt = "运行中，自 %[1]s 起"
	// zhStateDone: "done".
	zhStateDone = "已完成"
	// zhStateWithdrawn: "withdrawn".
	zhStateWithdrawn = "已撤回"
	// zhInterruptedStopped: "interrupted by a stop or a deploy; press Run again".
	zhInterruptedStopped = "因停止或部署而中断，请再次点击运行"

	// The Chinese names of the states, for the fallback line.
	// zhStateQueued: "queued".
	zhStateQueued = "排队中"
	// zhStateRunning: "running".
	zhStateRunning = "运行中"
	// zhStateRefused: "refused".
	zhStateRefused = "被拒绝"
	// zhStateFailed: "failed".
	zhStateFailed = "失败"
	// zhStateInterrupted: "interrupted".
	zhStateInterrupted = "已中断"

	// zhQueuedWaits: "waits for the scheduler's worker; a running reconcile or console run goes first".
	zhQueuedWaits = "等待调度器的工作进程；正在运行的对账或控制台运行优先"
	// zhQueuedStartsAfterFmt: "starts after HH:MM UTC (the slot of JOB)".
	zhQueuedStartsAfterFmt = "在 %[1]s UTC 之后开始（%[2]s 的时段）"
	// zhQueuedHeld: "held: the schedule is not read yet".
	zhQueuedHeld = "已搁置：尚未读取时间表"
	// zhQueuedWithdrawing: "withdrawal pending: it takes effect when the scheduler's worker is next free (a running reconcile can take up to two hours)".
	zhQueuedWithdrawing = "撤回待处理：调度器的工作进程下次空闲时生效（正在运行的对账最多可能需要两小时）"
	// zhQueuedStale: "still queued: the scheduler may have no console yet (it tries again on every turn), or its worker is busy".
	zhQueuedStale = "仍在排队：调度器可能还没有控制台（每一轮都会再试），或其工作进程正忙"

	// zhRefusedNoKey: "not a session of this job's calendar".
	zhRefusedNoKey = "不是此任务日历上的交易日"
	// zhRefusedNotDue: "the job's slot has not come".
	zhRefusedNotDue = "任务的时段还没到"
	// zhRefusedNotDueAtFmt: "the job's slot has not come: runs at HH:MM UTC".
	zhRefusedNotDueAtFmt = "任务的时段还没到：将在 %[1]s UTC 运行"
	// zhRefusedNoPlan: "no stored plan for this day (not a session, or the plan was not made)".
	zhRefusedNoPlan = "这一天没有已存的计划（不是交易日，或计划未生成）"
	// zhRefusedLeftOut: "the scheduler holds this job out".
	zhRefusedLeftOut = "调度器把这个任务排除在外"
	// zhRefusedNotRunnable: "this job cannot be run from the page".
	zhRefusedNotRunnable = "此任务不能从页面运行"
	// zhRefusedNotToday: "the day is not today any more in the job's zone".
	zhRefusedNotToday = "按任务所在时区，这一天已不是今天"
	// zhRefusedJobRunning: "this job is already running; press Run again when it ends".
	zhRefusedJobRunning = "此任务已在运行，结束后请再次点击运行"

	// zhFailedSlotNear: "stopped before the next key because a slot starts soon; press Run again after it".
	zhFailedSlotNear = "因时段即将开始，在下一个键之前停止；之后请再次点击运行"
	// zhFailedSlotNearAtFmt: "stopped before the next key because a slot starts at HH:MM UTC; press Run again after it".
	zhFailedSlotNearAtFmt = "因时段将在 %[1]s UTC 开始，在下一个键之前停止；之后请再次点击运行"
	// zhFailedLeaseHeld: "another run holds the lease".
	zhFailedLeaseHeld = "另一次运行持有租约"
	// zhFailedPlanFailed: "the plan of the day could not be read".
	zhFailedPlanFailed = "无法读取当天的计划"
	// zhFailedError: "the run failed with an error; see the scheduler log".
	zhFailedError = "运行出错失败，请查看调度器日志"
	// zhFailedRestart: "the scheduler restarted while it ran".
	zhFailedRestart = "运行期间调度器重启了"
)

// The force-run reasons beside a job row (docs/design/scheduler-per-job.md, Decisions).
const (
	// ZhForceMomentMix: "force comes with the late-collection design (each pull stored with its own time)".
	ZhForceMomentMix = "强制运行要等晚期采集设计落地（每次拉取按各自的时间存储）"
	// ZhForceAppendOnly: "a forced run adds executions by (alias, exec_id) and never replaces the day's capture".
	ZhForceAppendOnly = "强制运行按 (alias, exec_id) 追加成交，绝不替换当天已存的采集"
	// ZhForceInsertOnly: "a stored capture of a statement day is never replaced, so a forced run writes nothing new".
	ZhForceInsertOnly = "已存的对账单日采集绝不会被替换，所以强制运行不会写入任何新数据"
	// ZhForceAttemptRows: "a re-run adds one row under the next attempt, which replaces nothing".
	ZhForceAttemptRows = "重跑会在下一个尝试序号下新增一行，不替换任何内容"
	// ZhForceNotProved: "nothing read proves that a second run equals the first".
	ZhForceNotProved = "目前读到的内容无法证明第二次运行与第一次结果相同"
)

// Why a listed-only job cannot be run, and what would make it runnable.
const (
	// ZhWhyNoLowerBound: "a run before its slot would store pre-open prices as the open".
	ZhWhyNoLowerBound = "在时段之前运行会把开盘前的价格存成开盘价"
	// ZhNeedsLowerBound: "its Run must have a lower bound at the slot instant".
	ZhNeedsLowerBound = "它的 Run 必须在时段时刻设有下限"
	// ZhWhyNoDayGuard: "a late run makes a key that the open job answers late".
	ZhWhyNoDayGuard = "迟到的运行会生成一个键，而开盘任务会迟答这个键"
	// ZhNeedsDayGuard: "the plan job must refuse the day and the time that the pull refuses".
	ZhNeedsDayGuard = "计划任务必须拒绝拉取所拒绝的日期和时间"
	// ZhWhyHeavyAndCap: "the budget exceeds the run bound so a run is always cut, and the per-day cap in memory is shared with the scheduler".
	ZhWhyHeavyAndCap = "预算超过运行上限，所以运行总会被中断；内存中的每日上限与调度器共用"
	// ZhNeedsHeavyAndCap: "a console run must have a budget and a cap of its own".
	ZhNeedsHeavyAndCap = "控制台运行必须有自己的预算和上限"
	// ZhWhyCachesFailures: "a failed result is cached for the day, so a run neither retries nor can be forced".
	ZhWhyCachesFailures = "失败的结果会缓存一整天，所以运行既不会重试也无法强制"
	// ZhNeedsCachesFailure: "the cache must keep only successes, or Run must take a force flag".
	ZhNeedsCachesFailure = "缓存只能保留成功的结果，或者 Run 必须带强制标志"
)

const (
	// ZhNoteQuoteSnapshot: "its three keys, 09:45, 12:30 and 15:30 ET, share one scheduled instant, 15:30 ET, so all three wait for it;
	// only the 15:30 key can produce, and only until ten minutes after it; a 09:45 or 12:30 key that is still missing
	// ends no value (missed slot), as the scheduler's own tick at 15:30 would write".
	ZhNoteQuoteSnapshot = "它的三个键 09:45、12:30 和 15:30 ET 共用同一个计划时刻 15:30 ET，所以三个键都要等到那时；只有 15:30 的键能产出，且只在它之后十分钟内；仍然缺失的 09:45 或 12:30 键以无值（错过时段）结束，与调度器在 15:30 的自身轮次所写的一致" //nolint:lll // one string literal, as the English guard of cmd/ot reads it
)
