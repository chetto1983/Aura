/** jsdom has no EventSource: this one records what was opened and lets a test push frames. */
export class FakeEventSource {
  static instances: FakeEventSource[] = [];

  readonly url: string;
  closed = false;
  private readonly listeners = new Map<string, Set<EventListener>>();

  constructor(url: string | URL) {
    this.url = String(url);
    FakeEventSource.instances.push(this);
  }

  addEventListener(type: string, listener: EventListener): void {
    const listeners = this.listeners.get(type) ?? new Set<EventListener>();
    listeners.add(listener);
    this.listeners.set(type, listeners);
  }

  removeEventListener(type: string, listener: EventListener): void {
    this.listeners.get(type)?.delete(listener);
  }

  close(): void {
    this.closed = true;
  }

  push(frame: { readonly type: string } & Record<string, unknown>): void {
    const event = new MessageEvent(frame.type, { data: JSON.stringify(frame) });
    for (const listener of this.listeners.get(frame.type) ?? []) listener(event);
  }

  /** The open stream of one URL. */
  static open(url: string): FakeEventSource | undefined {
    return FakeEventSource.instances.find((source) => source.url === url && !source.closed);
  }
}
