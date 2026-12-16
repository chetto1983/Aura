export type AssetStatus =
  | 'created'
  | 'presigned'
  | 'uploaded'
  | 'accepted'
  | 'processing'
  | 'complete'
  | 'failed'
  | 'refused'
  | 'deleted'
  | 'canceled'
  // Written by the delete path and its idle sweep (internal/assets/delete_sweep.go), not by
  // the upload pipeline -- which is why it was missing here: the union only listed what the
  // upload path produces, so a swept asset fell through every switch to the default and a
  // vanishing file reported itself as still processing. The union is the aura.assets CHECK
  // (migration 0136), no more: 'indexed' and 'recovered' sat here, and the CHECK never
  // admitted either.
  | 'deleting';

// 'video' is what the server assigns to an .mp4/.webm upload (internal/assets/limits.go
// InferModality) even when the browser hinted 'unknown'.
export type AssetModality = 'document' | 'image' | 'audio' | 'video' | 'unknown';

export interface Asset {
  readonly id: string;
  readonly source_kind?: 'web' | 'telegram' | 'cli' | 'agent';
  readonly thread_id?: string;
  readonly scope?: 'thread' | 'library';
  readonly status: AssetStatus;
  readonly modality: AssetModality;
  readonly file_name: string;
  readonly mime_type: string;
  readonly declared_size_bytes: number;
  readonly size_bytes: number;
  readonly content_hash?: string;
  readonly metadata?: Readonly<Record<string, unknown>>;
  readonly document_id?: string;
  readonly summary?: string;
  readonly error_code?: string;
  readonly error_message?: string;
  readonly created_at?: string;
  readonly updated_at?: string;
}

export interface PresignResponse {
  readonly asset: Asset;
  readonly upload: {
    readonly upload_url: string;
    readonly method: string;
    readonly required_headers: Record<string, string>;
    readonly expires_at: string;
  };
}

export interface PresignAssetRequest {
  readonly thread_id: string;
  readonly scope?: 'thread' | 'library';
  readonly file_name: string;
  readonly mime_type: string;
  readonly size_bytes: number;
  readonly modality_hint: AssetModality;
}

export interface UploadItem {
  readonly localId: string;
  readonly file: File;
  readonly asset?: Asset;
  readonly progress: number;
  readonly status: 'queued' | 'uploading' | 'processing' | 'ready' | 'failed' | 'refused';
  readonly error?: string;
}
