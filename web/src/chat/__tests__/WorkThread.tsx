import {
  AssistantRuntimeProvider,
  ThreadPrimitive,
  useExternalStoreRuntime,
  type ThreadMessageLike,
} from '@assistant-ui/react';
import { AssistantMessage } from '../ExternalStoreChat_messages';

export interface Thread {
  readonly messages: readonly ThreadMessageLike[];
  readonly running?: boolean;
}

/** A thread's replies through the real runtime. */
export function WorkThread({ messages, running = false }: Thread) {
  const runtime = useExternalStoreRuntime<ThreadMessageLike>({
    messages,
    isRunning: running,
    convertMessage: (message) => message,
    onNew: () => Promise.resolve(),
  });
  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <ThreadPrimitive.Root>
        <ThreadPrimitive.Messages>
          {({ message }) =>
            message.role === 'user' ? null : <AssistantMessage conversationId="c" oneLine={false} />
          }
        </ThreadPrimitive.Messages>
      </ThreadPrimitive.Root>
    </AssistantRuntimeProvider>
  );
}
