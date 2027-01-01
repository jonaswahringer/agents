/* The model: what a diagram is about, before anything is placed or drawn. */
import assert from 'node:assert/strict';
import { test } from 'bun:test';
import { read } from '../language/read.mjs';
import { conversationOf, hasMore, partsIn, systemOf, systemsIn } from '../model/system.mjs';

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
test('a box that is used twice is a part of its own each time, and no id comes twice', () => {
  const all = systemsIn(systemOf(propsOf(SHOP), ids())), used = all.flatMap(s => [s, ...partsIn(s), ...s.links]).map(t => t.id);
  assert.equal(new Set(used).size, used.length);
  const [outer, inner] = all.map(s => partsIn(s).find(p => p.title === 'orders'));
  assert.notEqual(outer, inner);
  assert.equal(all[1].links[0].to, inner);
});
test('a sequence is the same kind of thing, and its boxes have nothing to open', () => {
  const talk = conversationOf(propsOf(`x = Sequence([a, b], [Message(a, b, "hi"), Message(b, a, "yes", {reply: true})], "Talk")
a = Box("A", "person", null, {text: "More.", source: "a.ts:1"})
b = Box("B", "service")`), ids()), [a, b] = talk.parts;
  assert.deepEqual(talk.links.map(l => [l.from, l.to, l.label, l.dashed]), [[a, b, 'hi', false], [b, a, 'yes', true]]);
  assert.deepEqual([...talk.parts, ...talk.links].map(hasMore), [false, false, false, false]);
  assert.equal(talk.title, 'Talk');
});
