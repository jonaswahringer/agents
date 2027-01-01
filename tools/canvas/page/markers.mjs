/* The attributes by which canvas.js finds its way in the markup that drawing/ and kit/ write.
   A new one belongs here too. tests/design.test.mjs checks that each is written, read and explained. */
export const MARKERS = {
  // A diagram and its views
  'data-diagram': 'a figure with one or more views, of which one shows, and the cards for all of them',
  'data-view': 'the diagram with one box open, by the id of the system inside it. The first one has none open',
  'data-go': 'opens a box: shows the view with this id',
  'data-shut': 'together with data-go: closes the box instead',
  'data-width': 'how wide an arrangement is at full size, in pixels',
  'data-zoom': 'a button that zooms in (1) or out (-1)',
  // Parts and links
  'data-id': 'a part or a link, with its id. The same one is in every arrangement',
  'data-from': 'the id of the part a link starts at',
  'data-to': 'the id of the part a link ends at',
  // Cards with details
  'data-for': 'the card of the part or link with this id',
  'data-close': 'the button that closes the card',
  // Paths
  'data-trace': 'a button that follows a path, with the number of the path',
  'data-steps': 'the list of steps of the path with this number',
  'data-step': 'one step, with the id of its link',
  // Everything else
  'data-tabs': 'a set of tabs and their panels',
  'data-table': 'a table that can be sorted and searched',
  'data-lines': 'a line chart that shows its values',
  'data-tip': 'the value to show next to the pointer',
  'data-tip-name': 'what that value is',
};
