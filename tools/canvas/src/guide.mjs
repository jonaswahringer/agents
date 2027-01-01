import { CHAPTERS, ROOT } from '../kit/index.mjs';
import { GROUPS } from '../kit/define.mjs';
import { library } from './read.mjs';

/** What an agent needs to know to write canvas text. Comes from the components, so it can't go out of date. */
export function guide() {
  const { components } = library.toSpec();
  return `# Canvas text

Each line is \`name = Component(arguments)\`. This is OpenUI Lang.

- Start with \`root = ${ROOT}(...)\`. A name can be used before its line comes.
- Arguments go by position, without names. \`?\` marks those you can leave out. To skip one in the middle, write null.
- \`more\` is an object and takes only the options listed: \`{outside: true}\`
- Text goes in double quotes, with \\n for a new line and \\" for a quote. Comments are lines that start with #.
- **bold**, \`code\` and [links](https://…) work in every \`text\`, in the \`summary\` and \`note\` of the Canvas, and in table cells. Titles and labels are plain.
- \`source\` is a place in a file, as "path:10-30". Canvas checks that it exists and links to it on GitHub. It never shows the code itself: say in \`text\` what it does.
- Write numbers as numbers: 2291 is shown as 2,291.
- Define each Box, Frame, Choice and traced Arrow in a line of its own, and use its name everywhere.
- Every name has to be used.

\`\`\`
root = Canvas("Checkout", [map], {summary: "Orders go through one API."})
map = Diagram([shopper, shop], [buys, Arrow(api, db, "stores order", "writes")], {traces: [Trace("buy something", [buys])]})
shopper = Box("shopper", "person")
shop = Frame("our servers", [api, db])
api = Box("orders API", "api", "Node.js", {source: "src/api.ts:10-32"})
db = Box("orders", "database", "Postgres")
buys = Arrow(shopper, api, "places order", "asks")
\`\`\`

${Object.entries(GROUPS).map(([name, members]) => `${name} means one of: ${members.join(', ')}.`).join('\n')}

${CHAPTERS.map(chapter => `## ${chapter.title}\n\n${chapter.components.map(({ name }) => `\`${components[name].signature}\`\n${components[name].description}`).join('\n\n')}`).join('\n\n')}
`;
}
