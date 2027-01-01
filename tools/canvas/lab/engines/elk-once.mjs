/* elkjs with today's options, but one instance for all tries. */
import ELK from 'elkjs/lib/elk.bundled.js';
import { elkLike } from './elk-like.mjs';
export { SMALLEST_SCALE } from '../common.mjs';

const elk = new ELK();
export const arrange = elkLike(g => elk.layout(g));
