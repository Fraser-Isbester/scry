// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

export type ErrorCode =
  | 'unauthorized'
  | 'forbidden'
  | 'not_found'
  | 'invalid'
  | 'conflict'
  | 'unavailable'
  | 'internal';

/** The server answered, and the answer was no. Nothing was done. */
export class ApiError extends Error {
  override name = 'ApiError';
  readonly status: number;
  readonly code: ErrorCode;

  constructor(status: number, code: ErrorCode, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

/**
 * No usable answer arrived. For a request that changes something this means
 * the outcome is unknown, not that it failed.
 */
export class NoAnswerError extends Error {
  override name = 'NoAnswerError';
}

const byStatus: Record<number, ErrorCode> = {
  400: 'invalid',
  401: 'unauthorized',
  403: 'forbidden',
  404: 'not_found',
  409: 'conflict',
  503: 'unavailable',
};

export function apiErrorFrom(status: number, body: string): ApiError {
  const code = byStatus[status] ?? 'internal';
  let message = '';
  try {
    const parsed: unknown = JSON.parse(body);
    if (typeof parsed === 'object' && parsed !== null && 'error' in parsed) {
      message = typeof parsed.error === 'string' ? parsed.error : '';
    }
  } catch {
    // A proxy in front of the server answers with HTML. The status is all we
    // can trust, and is what the person needs.
  }
  return new ApiError(status, code, message || `the server answered HTTP ${status}`);
}

export function isUnauthorized(err: unknown): boolean {
  return err instanceof ApiError && err.status === 401;
}

export function messageOf(err: unknown): string {
  return err instanceof Error && err.message ? err.message : String(err);
}
