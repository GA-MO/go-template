import type { LanguageModelV4StreamPart } from '@ai-sdk/provider'
import { InvalidToolInputError, isStepCount, simulateReadableStream, streamText, tool } from 'ai'
import { MockLanguageModelV4 } from 'ai/test'
import { z } from 'zod'

const out = new URL('../../internal/http/testdata/aisdk/', import.meta.url)

const usage = {
  inputTokens: { total: 1, noCache: 1, cacheRead: 0, cacheWrite: 0 },
  outputTokens: { total: 1, text: 1, reasoning: 0 }
}

const tools = {
  searchNotes: tool({
    description: 'Search the user notes by words in the title or body. Returns the newest matches first.',
    inputSchema: z.object({
      query: z.string().trim().min(1).max(100),
      limit: z.number().int().min(1).max(10).default(5)
    }),
    execute: async ({ query }) => {
      if (query === 'fail') throw new Error('database is down')
      return { total: 1, notes: [{ id: 'n1', title: 'Groceries', excerpt: 'milk and eggs' }] }
    }
  })
}

function toolCall(id: string, toolName: string, input: string): LanguageModelV4StreamPart[] {
  const half = Math.floor(input.length / 2)
  return [
    { type: 'tool-input-start', id, toolName },
    { type: 'tool-input-delta', id, delta: input.slice(0, half) },
    { type: 'tool-input-delta', id, delta: input.slice(half) },
    { type: 'tool-input-end', id },
    { type: 'tool-call', toolCallId: id, toolName, input },
    { type: 'finish', usage, finishReason: { unified: 'tool-calls', raw: 'tool_calls' } }
  ]
}

const answer: LanguageModelV4StreamPart[] = [
  { type: 'text-start', id: 't1' },
  { type: 'text-delta', id: 't1', delta: 'You need ' },
  { type: 'text-delta', id: 't1', delta: 'milk ' },
  { type: 'text-delta', id: 't1', delta: 'and eggs.' },
  { type: 'text-end', id: 't1' },
  { type: 'finish', usage, finishReason: { unified: 'stop', raw: 'stop' } }
]

const brokenAnswer: LanguageModelV4StreamPart[] = [
  { type: 'text-start', id: 't1' },
  { type: 'text-delta', id: 't1', delta: 'You need ' },
  { type: 'text-delta', id: 't1', delta: 'milk ' },
  { type: 'error', error: new Error('connection reset') }
]

const refused = 'refused' as const
type Step = LanguageModelV4StreamPart[] | typeof refused

const scenarios: Record<string, Step[]> = {
  'tool-then-answer': [toolCall('call-1', 'searchNotes', '{"query":"milk"}'), answer],
  'tool-input-outside-schema': [toolCall('call-1', 'searchNotes', '{"query":"","limit":500}'), answer],
  'tool-input-not-json': [toolCall('call-1', 'searchNotes', '{"query":'), answer],
  'unknown-tool': [toolCall('call-1', 'deleteEverything', '{}'), answer],
  'tool-fails': [toolCall('call-1', 'searchNotes', '{"query":"fail"}'), answer],
  'model-fails-mid-answer': [toolCall('call-1', 'searchNotes', '{"query":"milk"}'), brokenAnswer],
  'step-limit': Array.from({ length: 6 }, (_, i) => toolCall(`call-${i}`, 'searchNotes', '{"query":"milk"}')),
  'model-refuses-request': [refused],
  'model-refuses-second-request': [toolCall('call-1', 'searchNotes', '{"query":"milk"}'), refused]
}

function streamErrorText(error: unknown) {
  if (InvalidToolInputError.isInstance(error))
    return `The assistant called ${error.toolName} with input outside its schema.`
  return 'The assistant hit an error. Try again.'
}

const check = Bun.argv.includes('--check')
let stale = 0

for (const [name, steps] of Object.entries(scenarios)) {
  let call = 0
  const model = new MockLanguageModelV4({
    doStream: async () => {
      const step = steps[call++]
      if (!step || step === refused) throw new Error('400 the model refuses this request')
      return { stream: simulateReadableStream({ chunks: step }) }
    }
  })
  const result = streamText({
    model,
    instructions: 'fixture',
    messages: [{ role: 'user', content: 'hi' }],
    tools,
    stopWhen: isStepCount(5),
    onError: () => {}
  })
  const response = result.toUIMessageStreamResponse({ onError: streamErrorText })
  const headers = [...response.headers].map(([k, v]) => `${k}: ${v}`).join('\n')
  const content = `${headers}\n\n${await response.text()}`
  const file = Bun.file(new URL(`${name}.sse`, out))
  if (!check) {
    await Bun.write(file, content)
    console.log(`wrote ${name}.sse`)
  } else if (!(await file.exists()) || (await file.text()) !== content) {
    console.error(`${name}.sse differs from what the pinned AI SDK streams. Run make fixtures and review the diff.`)
    stale++
  }
}
if (check && stale === 0) console.log(`fixtures match the AI SDK in tools/uistream`)
process.exit(stale === 0 ? 0 : 1)
