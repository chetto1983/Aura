import { useCallback, useEffect, useState } from 'react';
import {
  fetchMediaCatalog,
  MediaCatalogError,
  type MediaCatalogModel,
  type MediaKind,
} from './mediaModelCatalog';
import { catalogError, type ModelCatalogState } from './useModelCatalog';

interface CatalogRequest {
  readonly kind: MediaKind;
  readonly enabled: boolean;
  readonly nonce: number;
  readonly refresh: boolean;
}

interface CatalogAnswer {
  readonly request: CatalogRequest;
  readonly models: readonly MediaCatalogModel[];
  readonly localSidecar: boolean | undefined;
  readonly error: string | undefined;
}

// useMediaModelCatalog keeps one picker catalogue. The daemon lists every one of them from
// OpenRouter whatever route the chat runs on, so a route change never asks again; `enabled` is
// true only while the rows show.
//
// Every change of kind or `enabled`, and every Refresh, is a new request, adjusted while
// rendering so the render that changed already reads as loading rather than as the previous
// answer. State is otherwise set only when an answer arrives. Each request's AbortController
// is its sequence ticket: a superseded request is aborted, and an answer that still arrives on
// an aborted signal (a server that ignored the abort) is dropped.
export function useMediaModelCatalog(
  kind: MediaKind,
  enabled: boolean,
): ModelCatalogState<MediaCatalogModel> {
  const [request, setRequest] = useState<CatalogRequest>({
    kind,
    enabled,
    nonce: 0,
    refresh: false,
  });
  const [answer, setAnswer] = useState<CatalogAnswer | undefined>(undefined);
  if (request.kind !== kind || request.enabled !== enabled) {
    setRequest({ kind, enabled, nonce: request.nonce + 1, refresh: false });
  }

  useEffect(() => {
    if (!request.enabled) return;
    const controller = new AbortController();
    async function run() {
      try {
        const { models, localSidecar } = await fetchMediaCatalog(
          request.kind,
          request.refresh,
          controller.signal,
        );
        if (controller.signal.aborted) return;
        setAnswer({ request, models, localSidecar, error: undefined });
      } catch (err) {
        if (controller.signal.aborted) return;
        const localSidecar = err instanceof MediaCatalogError ? err.localSidecar : undefined;
        setAnswer({ request, models: [], localSidecar, error: catalogError(err) });
      }
    }
    void run();
    return () => {
      controller.abort();
    };
  }, [request]);

  const reload = useCallback(() => {
    setRequest((previous) => ({ ...previous, nonce: previous.nonce + 1, refresh: true }));
  }, []);

  if (!enabled) return { models: [], status: 'idle', error: undefined, reload };
  if (answer?.request !== request) {
    // A refresh of the same list keeps it on screen; another kind never shows it.
    const sameList = answer?.request.kind === kind;
    return { models: sameList ? answer.models : [], status: 'loading', error: undefined, reload };
  }
  return {
    models: answer.models,
    localSidecar: answer.localSidecar,
    status: answer.error === undefined ? 'ready' : 'error',
    error: answer.error,
    reload,
  };
}
