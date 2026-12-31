// What a view of the browser posts to the server (prd.md §12), one post at a time: two in flight on
// separate connections can land out of order, and keystrokes that swap places type the wrong word.

export type LiveEvent = Readonly<Record<string, unknown>>;

export interface Post {
  readonly route: 'input' | 'view' | 'control' | 'back';
  readonly body: LiveEvent;
  readonly done?: ((accepted: boolean) => void) | undefined;
}

export interface LivePosts {
  readonly post: (next: Post) => void;
  /** Sends nothing more, and says nothing of what is on its way: a newer stream has the view. */
  readonly quit: () => void;
}

/** What the server takes in one post (internal/agui/browser_live.go, browserInputMaxEvents). */
const MOST_EVENTS = 200;

export function sessionPath(session: string): string {
  return `/api/browser/sessions/${encodeURIComponent(session)}`;
}

/** Whether nothing says that a post did its work. */
const lost = (res: Response | null) => res === null || res.status >= 500;

/** Asking twice for control or for a size is asking once. The rest is done once or not at all. */
const repeats = ({ route }: Post, res: Response | null) =>
  route === 'view' ? lost(res) : route === 'control' && res === null;

const writes = ({ body }: Post) => body.type === 'input_keyboard' && body.eventType === 'keyDown';

const liftsFinger = ({ body }: Post) =>
  body.eventType === 'touchEnd' || body.eventType === 'touchCancel';

/** A finger's position and the page's size matter only as they are now: a newer one takes the
 *  place of the one still waiting, with the time both moves took. Whatever comes between two of
 *  them keeps its order. */
function replaced(next: Post, last: Post | undefined): Post | null {
  if (last?.route !== next.route) return null;
  if (next.route === 'view') return next;
  if (next.body.eventType !== 'touchMove' || last.body.eventType !== 'touchMove') return null;
  return { ...next, body: { ...next.body, took: Number(last.body.took) + Number(next.body.took) } };
}

async function refusal(res: Response): Promise<unknown> {
  try {
    return ((await res.json()) as { error?: unknown } | null)?.error;
  } catch {
    return undefined;
  }
}

/**
 * The posts of one viewer, by the name its stream gave it: the server refuses one that arrives when
 * another has the page. Input that waits goes out together, since a phone's network takes as long
 * for one key as for thirty. `refused` hears why a post but a size's was turned down, and `textLost`
 * that something typed never got there: in a password the person could not see it.
 */
export function openPosts(
  session: string,
  viewer: string,
  refused: (error: unknown) => void,
  textLost: () => void,
): LivePosts {
  let waiting: Post[] = [];
  let delivering = false;
  let over = false;

  const ask = (route: Post['route'], body: LiveEvent) =>
    fetch(`${sessionPath(session)}/${route}?viewer=${encodeURIComponent(viewer)}`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
      // The last word of a view outlives the page that says it.
      keepalive: body.leave === true,
    }).catch(() => null);

  const takeNext = () => {
    const others = waiting.findIndex((post) => post.route !== 'input');
    const inputs = Math.min(others === -1 ? waiting.length : others, MOST_EVENTS);
    return waiting.splice(0, Math.max(inputs, 1));
  };

  const deliver = async (posts: readonly Post[]) => {
    const [first] = posts;
    if (first === undefined) return;
    const body = posts.length === 1 ? first.body : { events: posts.map((post) => post.body) };
    let res = await ask(first.route, body);
    if (repeats(first, res)) res = await ask(first.route, body);
    let lifted: Post | undefined;
    if (first.route === 'input' && lost(res)) {
      // A finger that the page thinks is still down makes every later touch wrong. No other input is
      // sent twice, or a key would be typed twice.
      const touch = posts.findLast((post) => post.body.type === 'input_touch');
      if (touch !== undefined && liftsFinger(touch) && (await ask('input', touch.body))?.ok)
        lifted = touch;
    }
    if (over) return;
    // A size that is refused leaves the page as it is, and nothing is said.
    if (res?.status === 409 && first.route !== 'view') refused(await refusal(res));
    if (lost(res) && posts.some(writes)) textLost();
    for (const post of posts) post.done?.(res?.ok === true || post === lifted);
  };

  const deliverAll = async () => {
    delivering = true;
    for (let posts = takeNext(); posts.length > 0; posts = takeNext()) await deliver(posts);
    delivering = false;
  };

  return {
    post: (next) => {
      if (over) return;
      const instead = replaced(next, waiting.at(-1));
      if (instead) waiting.pop();
      waiting.push(instead ?? next);
      if (!delivering) void deliverAll();
    },
    quit: () => {
      over = true;
      waiting = [];
    },
  };
}
