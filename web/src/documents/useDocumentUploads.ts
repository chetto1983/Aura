import { useEffect, useRef, useState } from 'react';
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import { refreshDocuments } from './documentQueries';
import { errorMessage, type DocumentRow } from './documentsApi';
import { getJSON } from '@/api/json';
import i18n from '@/i18n/i18n';
import { createFileManagerProvider } from '@/files/filesApi';

export interface UploadItem {
  readonly key: string;
  readonly name: string;
  readonly folder: string;
  readonly status: 'queued' | 'uploading' | 'waiting' | 'failed' | 'needs_file';
  readonly sourceKey?: string;
  /** When an answer last gave this file a document: an older one without it says nothing. */
  readonly foundAt?: number;
  /** The person has seen it understood: it goes when they leave the page. */
  readonly seen?: boolean;
  readonly error?: string | undefined;
  readonly file?: File | undefined;
}

/** An upload with the document it has become, once there is one. */
export type IncomingFile = UploadItem & { readonly row?: DocumentRow | undefined };

const storageKey = (identity: string) => `aura.documents.uploads.v1.${identity}`;
function restored(identity: string): UploadItem[] {
  if (!identity) return [];
  try {
    const raw: unknown = JSON.parse(sessionStorage.getItem(storageKey(identity)) ?? '[]');
    if (!Array.isArray(raw)) return [];
    return raw
      .filter((item: unknown): item is UploadItem => {
        if (!item || typeof item !== 'object') return false;
        const entry = item as Record<string, unknown>;
        return (
          typeof entry.key === 'string' &&
          typeof entry.name === 'string' &&
          typeof entry.folder === 'string' &&
          entry.seen !== true
        );
      })
      .map((item) => ({ ...item, status: item.sourceKey ? 'waiting' : 'needs_file' }));
  } catch {
    return [];
  }
}
function persist(identity: string, items: readonly UploadItem[]) {
  try {
    sessionStorage.setItem(
      storageKey(identity),
      JSON.stringify(items.map(({ file: _file, ...item }) => item)),
    );
  } catch {
    /* The in-memory queue remains usable when storage is unavailable. */
  }
}

/** Aura says nothing more about a document it has read or cannot read, or one the person has
 * confirmed. */
const settled = (row: DocumentRow) =>
  row.unreadable !== undefined || row.fill !== undefined || row.reviewed_at !== undefined;

/** The most files one lookup asks about: a page of the list, and half of what the server takes. */
const LOOKUP_GROUP = 100;

/** lookUp reads the documents these files have become, a group at a time. A failed group fails the
 * whole answer: a file it does not name is taken for gone. */
async function lookUp(keys: readonly string[], signal: AbortSignal) {
  const groups = Array.from({ length: Math.ceil(keys.length / LOOKUP_GROUP) }, (_, at) =>
    keys.slice(at * LOOKUP_GROUP, (at + 1) * LOOKUP_GROUP),
  );
  const answers = await Promise.all(
    groups.map((group) => {
      const query = new URLSearchParams({ file_type: 'all', limit: '100', counts: 'none' });
      group.forEach((key) => {
        query.append('source_key', key);
      });
      return getJSON<{ rows: readonly DocumentRow[] }>(
        `/api/documents?${query.toString()}`,
        signal,
      );
    }),
  );
  return { rows: answers.flatMap((answer) => answer.rows) };
}

/** The largest request the upload route reads (config.DefaultAssetMaxDocumentBytes). */
const LARGEST_UPLOAD = 100 * 1024 * 1024;

/** refusedUpload says why this file can never go up, before it is sent. */
function refusedUpload(file: File): string | undefined {
  if (file.size > LARGEST_UPLOAD) return i18n.t('documents.workspace.said.tooLarge');
  if (file.name.startsWith('.')) return i18n.t('documents.workspace.said.dotName');
  return undefined;
}

export function useDocumentUploads(identity: string) {
  const client = useQueryClient();
  const [state, setState] = useState(() => ({ identity, items: restored(identity) }));
  if (state.identity !== identity) setState({ identity, items: restored(identity) });
  const lifetime = useRef<{
    identity: string;
    controller: AbortController;
    running: boolean;
  } | null>(null);
  const items = state.identity === identity ? state.items : [];
  const itemsRef = useRef(items);
  useEffect(() => {
    const session = { identity, controller: new AbortController(), running: false };
    lifetime.current = session;
    itemsRef.current = restored(identity);
    return () => {
      session.controller.abort();
    };
  }, [identity]);

  function update(
    session: NonNullable<typeof lifetime.current>,
    change: (current: UploadItem[]) => UploadItem[],
  ) {
    if (session.controller.signal.aborted || lifetime.current !== session) return;
    const next = change(itemsRef.current);
    if (next === itemsRef.current) return;
    itemsRef.current = next;
    persist(session.identity, next);
    setState({ identity: session.identity, items: next });
  }
  /** As update, for what a render of this identity asks. */
  function change(apply: (current: UploadItem[]) => UploadItem[]) {
    const session = lifetime.current;
    if (session?.identity === identity) update(session, apply);
  }

  async function drain(session: NonNullable<typeof lifetime.current>) {
    if (session.running) return;
    session.running = true;
    try {
      while (!session.controller.signal.aborted) {
        const item = itemsRef.current.find((entry) => entry.status === 'queued' && entry.file);
        if (!item?.file) break;
        const patch = (values: Partial<UploadItem>) => {
          update(session, (current) =>
            current.map((entry) => (entry.key === item.key ? { ...entry, ...values } : entry)),
          );
        };
        const refused = refusedUpload(item.file);
        if (refused !== undefined) {
          // Without its file the row offers no "Riprova", which could not succeed.
          patch({ status: 'failed', error: refused, file: undefined });
          continue;
        }
        patch({ status: 'uploading' });
        try {
          const form = new FormData();
          form.append('file', item.file);
          const uploaded = await createFileManagerProvider().send<{ id: string }>(
            `upload?id=${encodeURIComponent(item.folder)}`,
            'POST',
            form,
            undefined,
            session.controller.signal,
          );
          if (typeof uploaded.id !== 'string' || !uploaded.id.startsWith('/'))
            throw new Error('Invalid upload response');
          patch({
            status: 'waiting',
            sourceKey: uploaded.id.slice(1),
            file: undefined,
            error: undefined,
          });
        } catch (error) {
          patch({ status: 'failed', error: errorMessage(error) });
        }
      }
    } finally {
      session.running = false;
    }
  }

  const keys = items.flatMap((item) =>
    item.status === 'waiting' && item.sourceKey ? [item.sourceKey] : [],
  );
  const lookup = useQuery({
    queryKey: ['documents', identity, 'uploads', keys],
    enabled: !!identity && keys.length > 0,
    queryFn: ({ signal }) => lookUp(keys, signal),
    // A new upload changes the key: what was already known stays on the page meanwhile.
    placeholderData: keepPreviousData,
    refetchInterval: ({ state: { data } }) =>
      keys.every((key) => data?.rows.some((row) => row.source_key === key && settled(row)))
        ? false
        : 3000,
    retry: false,
  });
  const found = new Map(lookup.data?.rows.map((row) => [row.source_key, row]));
  // A paper that arrives or is read changes the list, the counts and the names behind them.
  const progress = [...found.values()]
    .map((row) => `${row.id} ${row.fill ?? ''}`)
    .sort()
    .join('\n');
  useEffect(() => {
    if (progress === '') return;
    void refreshDocuments(client, identity);
    void client.invalidateQueries({ queryKey: ['document', identity] });
  }, [progress, identity, client]);

  // A document that is no longer found was trashed, purged or renamed: its row goes with it. Only an
  // answer newer than the one that had it says so: a failed or older one says nothing.
  const { data, dataUpdatedAt, isPlaceholderData } = lookup;
  useEffect(() => {
    if (!data || isPlaceholderData) return;
    const held = new Set(data.rows.map((row) => row.source_key));
    change((current) => {
      const next = current.flatMap((item) => {
        if (item.status !== 'waiting' || !item.sourceKey || !keys.includes(item.sourceKey))
          return [item];
        const newer = dataUpdatedAt > (item.foundAt ?? 0);
        if (held.has(item.sourceKey)) return [newer ? { ...item, foundAt: dataUpdatedAt } : item];
        return newer && item.foundAt !== undefined ? [] : [item];
      });
      const same =
        next.length === current.length && next.every((item, index) => item === current[index]);
      return same ? current : next;
    });
  });

  return {
    items: items.map((item): IncomingFile => ({
      ...item,
      row: item.sourceKey ? found.get(item.sourceKey) : undefined,
    })),
    lookupFailed: lookup.isError,
    add: (files: readonly File[]) => {
      const session = lifetime.current;
      if (!identity || session?.identity !== identity) return;
      update(session, (current) => [
        ...current,
        ...files.map((file) => {
          const key = crypto.randomUUID();
          return {
            key,
            name: file.name,
            folder: `/uploads/${key}/`,
            file,
            status: 'queued' as const,
          };
        }),
      ]);
      void drain(session);
    },
    retry(key: string, file?: File) {
      const session = lifetime.current;
      if (!session || session.identity !== identity) return;
      update(session, (current) =>
        current.map((item) =>
          item.key === key && !item.sourceKey && (file ?? item.file)
            ? { ...item, file: file ?? item.file, status: 'queued', error: undefined }
            : item,
        ),
      );
      void drain(session);
    },
    dismiss(key: string) {
      change((current) =>
        current.filter(
          (item) => item.key !== key || item.status === 'uploading' || item.status === 'queued',
        ),
      );
    },
    markSeen(seen: readonly string[]) {
      change((current) =>
        current.some((item) => !item.seen && seen.includes(item.key))
          ? current.map((item) => (seen.includes(item.key) ? { ...item, seen: true } : item))
          : current,
      );
    },
    forgetSeen() {
      change((current) =>
        current.some((item) => item.seen) ? current.filter((item) => !item.seen) : current,
      );
    },
  };
}
