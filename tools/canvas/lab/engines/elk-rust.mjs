/* ELK translated to Rust and compiled to WebAssembly (@openedges/elk-layout), with today's options. */
import { createRequire } from 'node:module';
import { elkLike } from './elk-like.mjs';
export { SMALLEST_SCALE } from '../common.mjs';

const ELK = createRequire(import.meta.url)('@openedges/elk-layout'), elk = new ELK();
export const arrange = elkLike(g => elk.layout(g));
