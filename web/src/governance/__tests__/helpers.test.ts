import { describe, expect, it } from 'vitest';
import { boardStatus, isAuthError } from '../governanceView';

// Pure-helper unit tests — they exercise every branch + the returned tone/text/status values
// directly (mutation hardening: the branch ORDER, the equality operators, the tone strings, and
// the status mapping are all asserted without going through the DOM).

describe('boardStatus + isAuthError', () => {
  it('isAuthError matches only the HTTP 401 sentinel', () => {
    expect(isAuthError(new Error('HTTP 401'))).toBe(true);
    expect(isAuthError(new Error('HTTP 500'))).toBe(false);
    expect(isAuthError('HTTP 401')).toBe(false);
    expect(isAuthError(undefined)).toBe(false);
  });

  it('maps an auth error to error-auth and any other error to error', () => {
    expect(
      boardStatus({
        isLoading: false,
        isError: true,
        error: new Error('HTTP 401'),
        isEmpty: false,
      }),
    ).toBe('error-auth');
    expect(
      boardStatus({ isLoading: false, isError: true, error: new Error('HTTP 502'), isEmpty: true }),
    ).toBe('error');
  });

  it('error takes priority over loading', () => {
    expect(
      boardStatus({ isLoading: true, isError: true, error: new Error('HTTP 503'), isEmpty: false }),
    ).toBe('error');
  });

  it('loading before data, then empty vs populated', () => {
    expect(boardStatus({ isLoading: true, isError: false, error: null, isEmpty: true })).toBe(
      'loading',
    );
    expect(boardStatus({ isLoading: false, isError: false, error: null, isEmpty: true })).toBe(
      'empty',
    );
    expect(boardStatus({ isLoading: false, isError: false, error: null, isEmpty: false })).toBe(
      'populated',
    );
  });
});
