package temporal

import "github.com/AspirinMX/yuki/internal/core/agent"

// Re-export durable loop identifiers from core/agent for callers in delivery/temporal.
const (
	AssistantLoopWorkflowName   = agent.AssistantLoopWorkflowName
	ScheduleTriggerWorkflowName = agent.ScheduleTriggerWorkflowName
	ProactiveTickWorkflowName   = agent.ProactiveTickWorkflowName
	ProactiveTickScheduleID     = agent.ProactiveTickScheduleID
	SigUserMessage              = agent.SigUserMessage
	SigScheduleDue              = agent.SigScheduleDue
	SigCancel                   = agent.SigCancel
)

type (
	UserMessageSignal    = agent.UserMessageSignal
	ScheduleDueSignal    = agent.ScheduleDueSignal
	CancelSignal         = agent.CancelSignal
	LoopWorkflowInput    = agent.LoopWorkflowInput
	ScheduleTriggerInput = agent.ScheduleTriggerInput
)

var WorkflowIDForAssistant = agent.WorkflowIDForAssistant
