/* A diagram is arranged for three widths, because what reads left to right on a desktop has to go
   top to bottom on a phone. page/canvas.css shows the one that fits. */
export const WIDTHS = [{ name: 'l', width: 1040 }, { name: 'm', width: 700 }, { name: 's', width: 344 }];

/** Below this, text gets too small, so the diagram scrolls instead. */
export const SMALLEST_SCALE = 0.75;

/* Every layout gets a graph and returns the arrangements to draw.

   graph        { items: [{ id, size(narrow) → {width, height}, items? }],   items makes it a frame
                  arrows: [{ id, from, to, label: {width, height} | null }] }
   arrangement  { widths: names from above, narrow, width, height,
                  places: Map id → {x, y, width, height},
                  routes: Map id → {points, label: {x, y} | null},
                  columns?: [{x, top}] }                                     lines below the boxes of a sequence */
