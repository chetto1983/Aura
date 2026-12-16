import { describe, expect, it } from 'vitest';
import type { Asset } from '../attachments/types';
import { groupArtifactVersions, versionOf } from './artifactVersions';

function asset(id: string, over: Partial<Asset> = {}): Asset {
  return {
    id,
    status: 'accepted',
    modality: 'document',
    file_name: 'bundle.html',
    mime_type: 'text/html',
    declared_size_bytes: 1,
    size_bytes: 1,
    source_kind: 'agent',
    ...over,
  };
}

const at = (day: number) => `2026-12-${String(day).padStart(2, '0')}T00:00:00Z`;
const delivery = (id: string, day: number, hash: string, boxPath = '/workspace/a/bundle.html') =>
  asset(id, { created_at: at(day), content_hash: hash, metadata: { box_path: boxPath } });

describe('groupArtifactVersions', () => {
  it('groups agent assets by box path, oldest version first', () => {
    const groups = groupArtifactVersions([
      delivery('v2', 2, 'h2'),
      delivery('v1', 1, 'h1'),
      asset('upload', { source_kind: 'web', metadata: { box_path: '/workspace/a/bundle.html' } }),
    ]);
    expect(groups).toHaveLength(1);
    expect(groups[0]?.key).toBe('/workspace/a/bundle.html');
    expect(groups[0]?.versions.map((v) => v.asset.id)).toEqual(['v1', 'v2']);
  });

  it('collapses consecutive equal content hashes', () => {
    const groups = groupArtifactVersions([
      delivery('a1', 1, 'A'),
      delivery('a2', 2, 'A'),
      delivery('b1', 3, 'B'),
    ]);
    const versions = groups[0]?.versions ?? [];
    expect(versions).toHaveLength(2);
    expect(versions[0]?.asset.id).toBe('a1');
    expect(versions[0]?.assetIds).toEqual(['a1', 'a2']);
    expect(versions[1]?.assetIds).toEqual(['b1']);
  });

  it('keeps a non-consecutive repeat as its own version', () => {
    const groups = groupArtifactVersions([
      delivery('a1', 1, 'A'),
      delivery('b1', 2, 'B'),
      delivery('a2', 3, 'A'),
    ]);
    expect(groups[0]?.versions).toHaveLength(3);
  });

  it('an asset without a box path is a group of its own', () => {
    const groups = groupArtifactVersions([
      asset('img1', { created_at: at(1), content_hash: 'X' }),
      asset('img2', { created_at: at(2), content_hash: 'X', metadata: { box_path: '' } }),
      asset('img3', { created_at: at(3), content_hash: 'X', metadata: { box_path: 7 } }),
    ]);
    expect(groups.map((g) => g.versions.length)).toEqual([1, 1, 1]);
    expect(new Set(groups.map((g) => g.key)).size).toBe(3);
  });

  it('drops deleted and canceled assets before grouping', () => {
    const groups = groupArtifactVersions([
      delivery('a1', 1, 'A'),
      { ...delivery('gone', 2, 'B'), status: 'deleted' },
      { ...delivery('nope', 3, 'C'), status: 'canceled' },
      delivery('a2', 4, 'A'),
    ]);
    expect(groups[0]?.versions).toHaveLength(1);
    expect(groups[0]?.versions[0]?.assetIds).toEqual(['a1', 'a2']);
  });

  it('orders groups by their newest version, newest first', () => {
    const groups = groupArtifactVersions([
      delivery('a1', 1, 'A', '/workspace/a.html'),
      delivery('b1', 2, 'B', '/workspace/b.html'),
      delivery('a2', 3, 'C', '/workspace/a.html'),
    ]);
    expect(groups.map((g) => g.key)).toEqual(['/workspace/a.html', '/workspace/b.html']);
  });

  it('survives a missing or garbage created_at', () => {
    const groups = groupArtifactVersions([
      asset('x', { metadata: { box_path: '/workspace/x.html' } }),
      asset('y', { created_at: 'not a date', metadata: { box_path: '/workspace/x.html' } }),
    ]);
    expect(groups).toHaveLength(1);
    expect(groups[0]?.versions.length).toBeGreaterThan(0);
  });
});

describe('versionOf', () => {
  it('finds a collapsed asset id', () => {
    const groups = groupArtifactVersions([
      delivery('a1', 1, 'A'),
      delivery('a2', 2, 'A'),
      delivery('b1', 3, 'B'),
    ]);
    const found = versionOf(groups, 'a2');
    expect(found?.index).toBe(0);
    expect(found?.group.key).toBe('/workspace/a/bundle.html');
    expect(versionOf(groups, 'b1')?.index).toBe(1);
    expect(versionOf(groups, 'missing')).toBeNull();
  });
});
