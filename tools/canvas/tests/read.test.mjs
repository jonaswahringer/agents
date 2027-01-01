/* Reading canvas text: the examples and the guide are right, and every mistake is named with its line. */
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { describe, test } from 'bun:test';
import { COMPONENTS } from '../kit/index.mjs';
import { GROUPS } from '../kit/define.mjs';
import { dateTicks } from '../kit/plans.mjs';
import { niceTicks } from '../kit/numbers.mjs';
import { guide } from '../language/guide.mjs';
import { read } from '../language/read.mjs';
import { openFolder } from '../language/places.mjs';
import { textWidth, wrap } from '../drawing/text.mjs';
import { ROOT } from './helpers.mjs';

/** Places in code have tests of their own, so here every place exists. */
const problems = (text, find = place => ({ place, url: null })) => read(text, find).problems.map(p => `${p.line}: ${p.message}`);
const page = block => `root = Canvas("T", [x])\nx = ${block}`;

describe('examples', () => {
  const find = openFolder(ROOT);
  const folder = new URL('../examples/', import.meta.url);
  const files = readdirSync(folder).filter(f => f.endsWith('.canvas'));
  for (const file of files) test(file, () => assert.deepEqual(problems(readFileSync(new URL(file, folder), 'utf8'), find), []));
  test('together they show every component', () => {
    const all = files.map(f => readFileSync(new URL(f, folder), 'utf8')).join('\n');
    assert.deepEqual(COMPONENTS.map(c => c.name).filter(name => !all.includes(`${name}(`)), []);
  });
});

describe('guide', () => {
  test('explains every component, and its example has no problems', () => {
    const text = guide();
    for (const { name } of COMPONENTS) assert.match(text, new RegExp(`^\`${name}\\(`, 'm'));
    assert.deepEqual(problems(/```\n([^]*?)```/.exec(text)[1]), []);
  });
  test('groups name components that exist', () => {
    const names = new Set(COMPONENTS.map(c => c.name));
    assert.deepEqual(Object.values(GROUPS).flat().filter(n => !names.has(n)), []);
  });
});

describe('problems', () => {
  const cases = {
    'nothing to draw': ['x = Text("a")', /^1: Nothing to draw/],
    'a stray line': [`${page('Text("a")')}\nhello there`, /^3: Not a statement: hello there/],
    'a name defined twice': [`${page('Text("a")')}\nx = Text("b")`, /^3: "x" is already defined in line 2/],
    'a bracket that stays open': [page('Text("a"'), /^2: A bracket is never closed/],
    'a quote that stays open': [page('Text("a)'), /^2: A quote is never closed/],
    'a name that is not defined': ['root = Canvas("T", [\n  y\n])', /^2: "y" is used but never defined/],
    'a name that is not used': [`${page('Text("a")')}\ny = Text("b")`, /^3: "y" is defined but never used/],
    'an unknown component': [page('Txt("a")'), /^2: .*Unknown component "Txt"/],
    'a wrong kind': [page('Diagram([a], [])\na = Box("A", "thing")'), /^3: .*"person", "app"/],
    'a kind that is too general': [page('Diagram([a], [])\na = Box("A", "code")'), /^3: .*"frontend", "backend"/],
    'an unknown option': [page('Diagram([a], [])\na = Box("A", "service", null, {outsid: true})'), /^3: Box has no option "outsid"/],
    'too many arguments': [page('Text("a", "b")'), /^2: .*takes 1 arg/],
    'a component in the wrong place': [page('Diagram([Text("a")], [])'), /^2: Diagram takes one of Box, Choice, Frame, not Text/],
    'text in the wrong place': [page('Stats(["a"])'), /^2: Stats takes Stat, not "a"/],
    'an arrow to a box outside the diagram': [page('Diagram([a], [Arrow(a, b)])\na = Box("A", "service")\nb = Box("B", "service")'), /^2: .*uses "b", which is not in the items/],
    'an arrow to a box without a name': [page('Diagram([a], [Arrow(a, Box("B", "service"))])\na = Box("A", "service")'), /^2: .*without a name/],
    'a box that is there twice': [page('Diagram([a, f], [])\na = Box("A", "service")\nf = Frame("F", [a])'), /^2: .*"a" is in it twice/],
    'a diagram inside itself': [page('Diagram([a], [])\na = Box("A", "service", null, {inside: x})'), /"x" contains itself/],
    'a trace with an arrow of its own': [page('Diagram([a, b], [Arrow(a, b, "x", "asks")], {traces: [Trace("t", [Arrow(a, b, "x", "asks")])]})\na = Box("A", "service")\nb = Box("B", "service")'), /by name/],
    'missing values': [page('Lines(["a", "b"], [Line("l", [1])])'), /^2: .*"l" has 1 values for 2 labels/],
    'a row that is too short': [page('Table(["a", "b"], [["1"]])'), /^2: .*row 1 has 1 cells for 2 columns/],
    'a bar below zero': [page('Bars([Bar("a", -1)])'), /below zero/],
    'five lines': [page(`Lines(["a", "b"], [${'Line("l", [1, 2]), '.repeat(5).slice(0, -2)}])`), /at most 4/],
    'a date that does not exist': [page('Timeline([Span("s", "2027-02-30")])'), /not a date/],
    'a month that does not exist': [page('Timeline([Span("s", "2027-13-01")])'), /not a date/],
    'nothing in a list': [page('Diagram([null], [])'), /^2: Diagram: null can't be in a list/],
    'an arrow without an action': [page('Diagram([a, b], [Arrow(a, b, "x")])\na = Box("A", "service")\nb = Box("B", "service")'), /^2: .*from "A" to "B" needs an action: asks, reads/],
    'an action that does not exist': [page('Diagram([a, b], [x1])\nx1 = Arrow(a, b, "x", "calls")\na = Box("A", "service")\nb = Box("B", "service")'), /^3: .*"asks", "reads"/],
    'an arrow from nowhere': [page('Diagram([a], [b])\na = Box("A", "service")\nb = Arrow(null, a)'), /^4: /],
    'a conversation of boxes without names': [page('Sequence([Box("A", "service"), Box("B", "service")], [Message(Box("A", "service"), Box("B", "service"), "hi")])'), /^2: .*different boxes/],
    'an end before the start': [page('Timeline([Span("s", "2027-02-03", "2027-02-01")])'), /ends before it starts/],
    'a pick that is no option': [page('Compare(["a", "b"], [Row("r", ["1", "2"])], "c")'), /not an option/],
  };
  for (const [name, [text, expected]] of Object.entries(cases)) test(name, () => assert.match(problems(text).join('\n'), new RegExp(expected.source, 'm')));

  describe('inside a box', () => {
    const shop = (arrow, inside = '[cart]') => page(`Diagram([user, shop], [Arrow(user, shop, "order", "asks")])\nuser = Box("shopper", "person")\nshop = Box("Shop", "service", null, {inside: d})\nd = Diagram(${inside}, [${arrow}])\ncart = Box("Cart", "module")`);
    test('an arrow points at what stands around the box by name or title', () => {
      for (const name of ['user', 'shopper']) assert.deepEqual(problems(shop(`Arrow("${name}", cart, "order", "asks")`)), []);
    });
    test('a name that is not there is a mistake, and the message lists the others', () => {
      assert.match(problems(shop('Arrow("usr", cart, "order", "asks")')).join('\n'), /^5: Diagram: an arrow points at "usr", but nothing around it has that name\. There is user$/);
      assert.match(problems(page('Diagram([a], [Arrow("b", a, "x", "asks")])\na = Box("A", "service")')).join('\n'), /it is not inside a box/);
    });
    test('the box itself is not around what is in it', () => assert.match(problems(shop('Arrow("shop", cart, "order", "asks")')).join('\n'), /points at "shop"/));
    test('a second box for the same thing is a mistake', () => {
      assert.match(problems(shop('Arrow(again, cart, "order", "asks")', '[again, cart]') + '\nagain = Box("shopper", "person")').join('\n'), /"shopper" stands around this box already, as user/);
    });
    test('a circle is one problem, and the message says how to do without', () => {
      const found = problems(shop('Arrow(shop, cart, "order", "asks")'));
      assert.equal(found.length, 1, found.join('\n'));
      assert.match(found[0], /"shop" contains itself\. .*Arrow\(part, "shop", \.\.\.\)/);
    });
  });
  test('a mistake in a box used twice is reported once', () => {
    assert.equal(problems(page('Diagram([a, b], [Arrow(a, b), Arrow(b, a)])\na = Box("A", "thing")\nb = Box("B", "service")')).filter(p => p.startsWith('3:')).length, 1);
  });
  test('comments, fences, brackets in text and statements over several lines are fine', () => {
    assert.deepEqual(problems('```\n# a "comment (\nroot = Canvas("T",\n  [x])\n\n// more\nx = Text("a ) ] \\" b")\n```\n'), []);
  });
});

describe('sizes', () => {
  test('text wraps without losing anything', () => {
    for (const text of ['one two three', 'tools/redline/src/conversation.mjs', 'x'.repeat(50), '漢字漢字漢字漢字漢字漢字']) {
      const lines = wrap(text, 12, 80);
      assert.equal(lines.join('').replace(/ /g, ''), text.replace(/ /g, ''));
      for (const line of lines) assert.ok(textWidth(line, 12) <= 80, line);
    }
  });
  test('ticks are round and cover the values', () => {
    assert.deepEqual(niceTicks(0, 17.4), [0, 5, 10, 15, 20]);
    assert.deepEqual(niceTicks(0, 0.0231), [0, 0.01, 0.02, 0.03]);
    assert.deepEqual(niceTicks(-3, 9), [-5, 0, 5, 10]);
    assert.ok(niceTicks(0, 0).length > 1);
  });
  test('a timeline has a few ticks, from days to years', () => {
    const at = text => Date.parse(`${text}T00:00:00Z`);
    for (const end of ['2027-01-06', '2027-02-10', '2027-03-20', '2027-12-31', '2031-05-01', '2060-01-01']) {
      const ticks = dateTicks(at('2027-01-04'), at(end));
      assert.ok(ticks.length >= 1 && ticks.length <= 8, `${end}: ${ticks.map(t => t.label)}`);
      assert.ok(ticks.every(t => t.time >= at('2027-01-04') && t.time < at(end)), end);
    }
    assert.equal(dateTicks(at('2027-01-06'), at('2027-02-10'))[0].label, '11 Jan');
  });
});
