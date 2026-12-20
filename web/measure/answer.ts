import type { paths } from '../ui/src/api/schema';

type Json<R> = R extends { content: { 'application/json': infer B } } ? B : never;

/**
 * The body the contract gives for a 200 answer to `method` on `path`: a
 * fixture that stands in for it is written `satisfies Answer<…>`, so a field
 * the API does not have, or one of the wrong type, fails `pnpm typecheck`.
 */
export type Answer<P extends keyof paths, M extends 'get' | 'post' | 'put' = 'get'> =
  NonNullable<paths[P][M]> extends { responses: { 200: infer R } } ? Json<R> : never;

/** An answer whose envelope carries its data, as every `ok` answer does. */
export type Answered<A extends { data?: unknown }> = A & { data: NonNullable<A['data']> };
