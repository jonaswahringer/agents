/* The model: what a diagram is about, before anything is placed or drawn. */
import assert from 'node:assert/strict';
import { test } from 'bun:test';
import { read } from '../language/read.mjs';
import { conversationOf, hasMore, partsIn, sceneOf, systemOf, systemsIn } from '../model/system.mjs';

const ids = () => { let n = 0; return () => `n${++n}`; };
const propsOf = text => {
  const { root, problems } = read(`root = Canvas("T", [x])\n${text}`, place => ({ place, url: null }));
  assert.deepEqual(problems, []);
  return root.props.blocks[0].props;
};
const SHOP = `x = Diagram([user, shop], [buys, stores], {title: "Shop", traces: [Trace("buy", [buys, stores])]})
user = Box("user", "person")
shop = Frame("our side", [api, db])
api = Box("api", "api", "Node.js", {type: "gateway", text: "Takes orders.", source: "a.ts:1", inside: deep})
db = Box("orders", "database", null, {outside: true, mark: "new"})
buys = Arrow(user, api, "order", "asks", {source: ["a.ts:1", "b.ts:2"]})
stores = Arrow(api, db, null, "writes")
deep = Diagram([check, db], [Arrow(check, db, "row", "writes")], {title: "Checks"})
check = Box("check", "step")`;

test('a system knows its parts, links and paths', () => {
  const shop = systemOf(propsOf(SHOP), ids()), [user, side, api, db] = partsIn(shop);
  assert.deepEqual([user, side, api, db].map(p => [p.form, p.title]), [['box', 'user'], ['frame', 'our side'], ['box', 'api'], ['box', 'orders']]);
  assert.deepEqual(side.parts, [api, db]);
  assert.deepEqual([api.type, api.note, db.note ?? null, db.outside, db.mark], ['gateway', 'Node.js', null, true, 'new']);
  const [buys, stores] = shop.links;
  assert.deepEqual([buys.from, buys.to, stores.from, stores.to], [user, api, api, db]);
  assert.deepEqual([buys.label, stores.label, buys.sources], ['order', 'writes', ['a.ts:1', 'b.ts:2']]);
  assert.equal(shop.paths[0].title, 'buy');
  assert.deepEqual(shop.paths[0].steps.map(step => shop.links.indexOf(step)), [0, 1], 'the links themselves, not copies');
  assert.deepEqual([api, db, buys, stores].map(hasMore), [true, false, true, false]);
});
test('what opens from a box knows where it came from', () => {
  const shop = systemOf(propsOf(SHOP), ids()), [, inside] = systemsIn(shop), api = partsIn(shop)[2];
  assert.equal(systemsIn(shop).length, 2);
  assert.equal(api.inside, inside);
  assert.equal(inside.opener.system, shop);
  assert.equal(inside.opener.part, api);
  assert.equal(inside.title, 'Checks', 'its own name, not that of the box');
  assert.equal(shop.opener, null);
});
test('what already stands around a box is not drawn again inside it', () => {
  const shop = systemOf(propsOf(SHOP), ids()), [outer, inner] = systemsIn(shop), orders = partsIn(outer).find(p => p.title === 'orders');
  assert.deepEqual(partsIn(inner).map(p => p.title), ['check']);
  assert.equal(inner.links[0].to, orders);
  const used = [outer, inner].flatMap(s => [s, ...partsIn(s), ...s.links]).map(t => t.id);
  assert.equal(new Set(used).size, used.length);
});
test('with a box open, its arrows go on to what they are about inside', () => {
  const shop = systemOf(propsOf(SHOP), ids()), [, inside] = systemsIn(shop), [buys, stores] = shop.links, closed = sceneOf(shop), open = sceneOf(inside);
  assert.deepEqual(closed.links, [buys, stores]);
  assert.ok(partsIn(closed).every(p => !p.open));
  const api = partsIn(open).find(p => p.open);
  assert.deepEqual([api.title, api.parts.map(p => p.title)], ['api', ['check']]);
  // Nothing inside says more about the order, but the arrow to the database comes from a step now.
  assert.deepEqual(open.links.map(l => [l.from.title, l.to.title, l.label, l.continues]), [['user', 'api', 'order', undefined], ['check', 'orders', 'row', stores.id]]);
  assert.deepEqual(open.paths[0].steps, open.links, 'and so does the path');
  assert.deepEqual([open.title, open.id], ['Shop', inside.id]);
});
test('an arrow goes on only once, and with the same words if there is a choice', () => {
  const [, inside] = systemsIn(systemOf(propsOf(`x = Diagram([a, b], [Arrow(a, b, "one", "asks"), Arrow(a, b, "two", "asks")])
a = Box("A", "service")
b = Box("B", "service", null, {inside: d})
d = Diagram([a, c, e], [Arrow(a, c, "two", "asks"), Arrow(a, e, "three", "asks"), Arrow(a, c, "four", "asks")])
c = Box("C", "module")
e = Box("E", "module")`), ids()));
  assert.deepEqual(sceneOf(inside).links.map(l => [l.to.title, l.label, Boolean(l.continues)]), [['E', 'three', true], ['C', 'two', true], ['C', 'four', false]]);
});
test('an arrow that goes on inside keeps what there was to read, and a path of the same name goes on too', () => {
  const [, inside] = systemsIn(systemOf(propsOf(`x = Diagram([a, b], [go], {traces: [Trace("t", [go]), Trace("other", [go])]})
go = Arrow(a, b, "one", "asks", {text: "Why."})
a = Box("A", "service")
b = Box("B", "service", null, {inside: d})
d = Diagram([c, e], [into, on], {traces: [Trace("t", [into, on])]})
into = Arrow("a", c, "one", "asks")
on = Arrow(c, e, "two", "asks")
c = Box("C", "module")
e = Box("E", "module")`), ids()));
  const { links, paths } = sceneOf(inside);
  assert.deepEqual(links.map(l => [l.from.title, l.to.title, l.text]), [['A', 'C', 'Why.'], ['C', 'E', undefined]]);
  assert.deepEqual(paths.map(p => [p.title, p.steps.map(l => l.label)]), [['t', ['one', 'two']], ['other', ['one']]]);
});
test('a sequence is the same kind of thing, and its boxes have nothing to open', () => {
  const talk = conversationOf(propsOf(`x = Sequence([a, b], [Message(a, b, "hi"), Message(b, a, "yes", {reply: true})], "Talk")
a = Box("A", "person", null, {text: "More.", source: "a.ts:1"})
b = Box("B", "service")`), ids()), [a, b] = talk.parts;
  assert.deepEqual(talk.links.map(l => [l.from, l.to, l.label, l.dashed]), [[a, b, 'hi', false], [b, a, 'yes', true]]);
  assert.deepEqual([...talk.parts, ...talk.links].map(hasMore), [false, false, false, false]);
  assert.equal(talk.title, 'Talk');
});
