/* ELK's layered algorithm written again in TypeScript (@statelyai/layout), with today's options. */
import ELK from '@statelyai/layout/elkjs';
import { elkLike } from './elk-like.mjs';
export { SMALLEST_SCALE } from '../common.mjs';

const elk = new ELK();
export const arrange = elkLike(g => elk.layout(g));
