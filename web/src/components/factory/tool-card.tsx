import { CodeBlock } from "@/components/ai-elements/code-block"
import { MessageResponse } from "@/components/ai-elements/message"
import { Tool, ToolContent, ToolHeader, ToolInput } from "@/components/ai-elements/tool"
import type { Tool as ToolCall } from "@/lib/api"

import { TextDiff } from "./diff"

type State = "input-streaming" | "input-available" | "output-available" | "output-error"

const states: Record<string, State> = {
  pending: "input-streaming",
  in_progress: "input-available",
  completed: "output-available",
  failed: "output-error",
}

export function toolState(status?: string): State {
  return states[status ?? "pending"] ?? "input-streaming"
}

function relative(path: string): string {
  return path.startsWith("/work/") ? path.slice(6) : path
}

export function ToolCard({ tool, defaultOpen }: { tool: ToolCall; defaultOpen?: boolean }) {
  const input = (tool.input ?? {}) as Record<string, unknown>
  const command = tool.kind === "execute" && typeof input.command === "string" ? input.command : undefined
  const hasDiffs = (tool.diffs?.length ?? 0) > 0
  const showInput = !command && !hasDiffs && tool.input !== undefined && Object.keys(input).length > 0
  return (
    <Tool defaultOpen={defaultOpen ?? (hasDiffs || tool.status === "failed")} className="mb-0">
      <ToolHeader type="dynamic-tool" toolName={tool.kind ?? "tool"} title={tool.title || tool.kind || "Tool"} state={toolState(tool.status)} />
      <ToolContent className="space-y-3 p-3 pt-0">
        {command && <CodeBlock code={command} language="bash" />}
        {tool.diffs?.map((d, i) => (
          <div key={i} className="space-y-1">
            <div className="font-mono text-muted-foreground text-xs">{relative(d.path)}</div>
            <TextDiff path={d.path} oldText={d.oldText} newText={d.newText} />
          </div>
        ))}
        {showInput && <ToolInput input={tool.input} />}
        {tool.output?.map((o, i) => (
          <div key={i} className="max-h-96 overflow-auto rounded-md bg-muted/50 p-2 text-xs">
            <MessageResponse>{o}</MessageResponse>
          </div>
        ))}
      </ToolContent>
    </Tool>
  )
}
