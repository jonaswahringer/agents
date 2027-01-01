/* A diagram is arranged for three widths, because what reads left to right on a desktop has to go
   top to bottom on a phone. page/canvas.css shows the one that fits. */
export const WIDTHS = [{ name: 'l', width: 1040 }, { name: 'm', width: 700 }, { name: 's', width: 344 }];

/** Below this, text gets too small, so the diagram scrolls instead. */
export const SMALLEST_SCALE = 0.75;

/* Every layout gets a graph and returns the arrangements to draw. To change the engine, replace diagram.mjs and keep to this.

   graph        { items: [{ id, size(narrow) → {width, height}, inset: how far arrows stay away from its corners, if more than usual }
                          or a frame: { id, items, direction, size(narrow) → {width: at least, padding: {top, right, bottom, left},
                                                      words: [[from, to]], where its title and other words stand, from its left edge} }],
                                                      What an opened box holds may also stand to the right of the words instead of below them.
                  arrows: [{ id, from, to, label: {width, height} | null, continues }] }   from and to can be frames, and the same
   before       { graph, arrangements, opened }   when a box opened: how it was, and the id of the box, which is a frame now.
                                                  Everything else stays as close as possible to where it was.
                                                  An arrow that ended at the box and now goes on to something in it `continues` the old one, by id
   arrangement  { widths: names from above, narrow, width, height,
                  places: Map id → {x, y, width, height},
                  routes: Map id → {points, label: {x, y} | null},
                  columns?: [{x, top}] }                                     lines below the boxes of a sequence
   x and y count from the top left corner of the whole arrangement, also inside frames. A label's are its own corner.
   Routes run from the edge of `from` to the edge of `to`, also when the layout had to turn an arrow around.
   In a sequence they run between the lines below the boxes. */
