import type { Asset } from '../attachments/types';

// One artifact is every delivery of the same box path (metadata.box_path, recorded by the server
// from the path the agent passed to send_file). A delivery whose bytes equal the one before it is
// the same version, delivered twice, so it folds into that version.

export interface ArtifactVersion {
  /** The first asset of a run of equal content hashes. */
  readonly asset: Asset;
  /** Every asset id in that run, oldest first. */
  readonly assetIds: readonly string[];
}

export interface ArtifactGroup {
  readonly key: string;
  /** Oldest version first. */
  readonly versions: readonly ArtifactVersion[];
}

const created = (a: Asset) => a.created_at ?? '';

function groupKey(asset: Asset): string {
  const boxPath = asset.metadata?.box_path;
  return typeof boxPath === 'string' && boxPath !== '' ? boxPath : `asset:${asset.id}`;
}

function collapseEqualHashes(deliveries: readonly Asset[]): ArtifactVersion[] {
  const versions: { asset: Asset; assetIds: string[] }[] = [];
  let previousHash: string | undefined;
  for (const asset of deliveries) {
    const last = versions.at(-1);
    const hash = asset.content_hash;
    if (last !== undefined && hash !== undefined && hash !== '' && hash === previousHash) {
      last.assetIds.push(asset.id);
    } else {
      versions.push({ asset, assetIds: [asset.id] });
    }
    previousHash = hash;
  }
  return versions;
}

/** Agent deliveries (deleted and canceled dropped) grouped by box path, newest group first. */
export function groupArtifactVersions(assets: readonly Asset[]): ArtifactGroup[] {
  const byKey = new Map<string, Asset[]>();
  const oldestFirst = assets
    .filter((a) => a.source_kind === 'agent' && a.status !== 'deleted' && a.status !== 'canceled')
    .sort((a, b) => created(a).localeCompare(created(b)));
  for (const asset of oldestFirst) {
    const key = groupKey(asset);
    byKey.set(key, [...(byKey.get(key) ?? []), asset]);
  }
  return [...byKey.entries()]
    .map(([key, deliveries]) => ({ key, versions: collapseEqualHashes(deliveries) }))
    .sort((a, b) => newestCreated(b).localeCompare(newestCreated(a)));
}

function newestCreated(group: ArtifactGroup): string {
  const last = group.versions.at(-1);
  return last === undefined ? '' : created(last.asset);
}

/** The group holding `assetId` (a collapsed asset included) and its version index. */
export function versionOf(
  groups: readonly ArtifactGroup[],
  assetId: string,
): { group: ArtifactGroup; index: number } | null {
  for (const group of groups) {
    const index = group.versions.findIndex((v) => v.assetIds.includes(assetId));
    if (index >= 0) return { group, index };
  }
  return null;
}
