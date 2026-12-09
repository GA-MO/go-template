import { AbstractChat, type ChatState, type ChatStatus, DefaultChatTransport, type UIMessage } from 'ai'

class MemoryState implements ChatState<UIMessage> {
  status: ChatStatus = 'ready'
  error: Error | undefined = undefined
  messages: UIMessage[] = []
  pushMessage = (message: UIMessage) => {
    this.messages = [...this.messages, message]
  }
  popMessage = () => {
    this.messages = this.messages.slice(0, -1)
  }
  replaceMessage = (index: number, message: UIMessage) => {
    this.messages = this.messages.map((m, i) => (i === index ? message : m))
  }
  snapshot = <T>(thing: T): T => structuredClone(thing)
}

class Chat extends AbstractChat<UIMessage> {
  readonly memory: MemoryState

  constructor(api: string, token: string | undefined, onError: (error: Error) => void) {
    const memory = new MemoryState()
    super({
      state: memory,
      transport: new DefaultChatTransport({ api, headers: token ? { Authorization: `Bearer ${token}` } : undefined }),
      onError
    })
    this.memory = memory
  }
}

const [api, ...turns] = Bun.argv.slice(2)
if (!api || turns.length === 0) {
  console.error('usage: bun chat.ts <url of POST /chat> <user message>... (API token from AI_SDK_TOKEN)')
  process.exit(2)
}

const errors: string[] = []
const chat = new Chat(api, process.env.AI_SDK_TOKEN, (error) => errors.push(error.message))
for (const text of turns) {
  await chat.sendMessage({ text })
}
console.log(JSON.stringify({ status: chat.status, errors, messages: chat.memory.messages }, null, 2))
