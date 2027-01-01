# Inputs that break ELK

**Update:** causes 1 and 2 are fixed in `engines/elk/` (`elk-fixes.patch`, two lines). Cause 3 was no fault: the tip is exactly 10 px, and the bench counted 9.999999999999972 as too short. That is corrected in `metrics.mjs`. After that, all 6,051 drawings of the attack are free of faults, with the Rust build and with elkjs. What follows is the state before.

Every text shows the diagram with everything open. "Opened" says what starts closed: a frame closes to a box with `closed()` from `graphs.mjs`.
`node again.mjs` draws them all again, `ELKJS=1 node again.mjs` with elkjs. Widths: l 1040, m 700, s 344.

How often, in 6,051 drawings of 360 made-up diagrams (1,894 not opened, 4,157 openings). Both builds got the same 360 diagrams.

| Cause | Rust | elkjs |
| --- | --- | --- |
| 1. A box is stretched | 14 | 14 |
| 2. A line is slanted | 10 | 7 |
| 3. An arrow to its own box gets too short a tip | 2 | 2 |
| Nothing was drawn at all | 0 | 0 |
| Faults without opening anything | 0 | 0 |

All three come from opening a box. Causes 1 and 2 are in our own code, not in ELK.

## 1. Another box is stretched

`engines/elk/room.mjs`. `gap()` picks a line to push from that may touch the edge of a box (within 0.5 px). `at()` then leaves the top edge where it is, because it sits on the line, and pushes the bottom edge. So every box whose top or left edge is level with the bottom or right edge of the opened box grows with it. In the made-up diagrams one went from 76 to 628 px.

### Smallest without a frame

- Input: `small/size.canvas`. Opened: `b9`. Before it is opened it is `b9 = Box("b9", "service")`.
- Width l and m, direction right. Fault: `missing: b8 has the wrong size` (57 px high, drawn 113 px). `b8` has no arrows at all.
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([b5, b6, b7, b8, b9, b10], [Arrow(b5, b7, null, "uses"), Arrow(b5, b9, null, "uses"), Arrow(b7, b10, null, "uses"), Arrow(b5, b6, null, "uses")])
b5 = Box("legacy monolith (read only, to be removed in spring)", "service", "eu-west-1")
b6 = Box("b6", "service")
b7 = Box("b7", "service")
b8 = Box("b8", "service")
b9 = Frame("b9", [px3])
b10 = Box("b10", "service")
px3 = Box("px3", "service")
```

### The same with a box that has an arrow

- Input: `small/size2.canvas`. Opened: `b0`. Before it is opened it is `b0 = Box("customer portal", "service")`.
- Width m, direction right. Fault: `missing: b1 has the wrong size` (57 px high, drawn 241 px).
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([f0, b3], [Arrow(b0, b1, "on failure", "uses"), Arrow(b0, b2, null, "uses"), Arrow(b0, b3, null, "uses"), Arrow(qx2, qx3, null, "uses")])
b0 = Frame("b0", [qx2, qx3])
b1 = Box("b1", "service")
b2 = Box("b2", "service")
b3 = Box("b3", "service")
f0 = Frame("f0", [b0, b1, b2])
qx2 = Box("qx2", "service")
qx3 = Box("qx3", "service")
```

## 2. A slanted line

`engines/elk/slide.mjs`. `level()` decides with `===` whether a piece is upright. After opening, two points differ by rounding, such as 35.29999999999998 and 35.3, so a level piece counts as upright and is moved the wrong way. All 99 slanted candidates in these two inputs had such a step before `slide()` and none was slanted yet (`node dbg/why.mjs`).

### Smallest

- Input: `small/slanted.canvas`. Opened: `f1`.
- Width m, direction right. Fault: `slanted: b0→b2`.
- elkjs: clean here, the rounding falls differently. The next one fails in both.

```
root = Canvas("t", [d])
d = Diagram([f0, f1], [Arrow(b0, b1, null, "uses"), Arrow(b0, b2, null, "uses"), Arrow(b1, b4, null, "uses"), Arrow(f0, f1, null, "uses"), Arrow(b4, f0, null, "uses")])
b0 = Box("b0", "service")
b1 = Box("b1", "service")
b2 = Box("b2", "service")
b4 = Box("nightly reconciliation of every open invoice", "service")
f0 = Frame("f0", [b0, b1])
f1 = Frame("f1", [b2, b4])
```

### Fails in both builds

- Input: `small/slanted2.canvas`. Opened: `f0`.
- Width s, direction down. Fault: `slanted: b1→b9`.
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([f0, b4, b5, b6, b7, b8, b9], [Arrow(b1, b2, null, "uses"), Arrow(b2, b3, null, "uses"), Arrow(b3, b4, null, "uses"), Arrow(b5, b6, "失败后重新发送", "asks"), Arrow(b3, b7, "x", "uses"), Arrow(b5, b8, null, "uses"), Arrow(b6, b9, null, "starts"), Arrow(b4, b7, null, "uses"), Arrow(b1, b9, "写入订单记录", "uses")])
b1 = Box("b1", "service")
b2 = Box("b2", "service")
b3 = Box("b3", "service")
b4 = Box("b4", "service")
b5 = Box("b5", "service")
b6 = Box("b6", "service")
b7 = Box("b7", "service")
b8 = Box("b8", "service")
b9 = Box("b9", "service")
f0 = Frame("f0", [b1, b2, b3])
```

## 3. Too short a tip on an arrow from a box to itself

The arrow belongs to another box than the one that opens. Cause not looked into. These two did not get smaller than 11 boxes.

### First

- Input: `small/tip.canvas`. Opened: `b1`.
- Width s, direction down. Fault: `noTipRoom: b9→b9`.
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([b0, b1, b2, b3, f0, f1, f2], [Arrow(b0, b2, null, "sends"), Arrow(b2, b3, null, "starts"), Arrow(b0, b4, "x", "uses"), Arrow(b3, b5, "x", "reads"), Arrow(b3, b7, "失败后重新发送", "uses"), Arrow(b5, b8, "写入订单记录", "uses"), Arrow(b5, b9, null, "uses"), Arrow(b9, b10, null, "uses"), Arrow(b9, b11, null, "uses"), Arrow(b8, b11, null, "uses"), Arrow(b0, b10, null, "starts"), Arrow(b9, b9, null, "starts")])
b0 = Box("b0", "service")
b1 = Frame("b1", [qx3])
b2 = Box("b2", "service")
b3 = Box("b3", "service")
b4 = Box("the service that nobody dares to touch since the migration", "service")
b5 = Box("b5", "service")
b7 = Box("b7", "service")
b8 = Box("b8", "service")
b9 = Box("支付网关与对账中心", "service")
b10 = Box("b10", "service")
b11 = Box("b11", "service")
f0 = Frame("f0", [b4, b5, b7])
f1 = Frame("everything that only runs inside of the private network", [b8, b9])
f2 = Frame("f2", [b10, b11])
qx3 = Box("qx3", "service")
```

### Second

- Input: `small/tip2.canvas`. Opened: `b1`. Before it is opened it is `b1 = Box("b1", "service")`.
- Width s, direction down. Fault: `noTipRoom: b8→b8`.
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([f0, b4, f1, b8, b9, b10, f2], [Arrow(b1, b4, null, "uses"), Arrow(b2, b6, null, "uses"), Arrow(b4, b8, "new orders", "sends"), Arrow(b7, b9, null, "uses"), Arrow(b10, b11, null, "uses"), Arrow(b8, b12, "every 5 min", "uses"), Arrow(b9, b13, "x", "uses"), Arrow(b8, b11, "on failure", "uses"), Arrow(b1, b7, null, "sends"), Arrow(b8, b8, null, "reads")])
b1 = Frame("b1", [qx3])
b2 = Box("vector index", "service")
b4 = Box("nightly reconciliation of every open invoice", "service")
b6 = Box("b6", "service", "since 2019, two owners")
b7 = Box("b7", "service")
b8 = Box("b8", "service")
b9 = Box("b9", "service")
b10 = Box("vector index", "service")
b11 = Box("b11", "service")
b12 = Box("nightly reconciliation of every open invoice", "service")
b13 = Box("b13", "service")
f0 = Frame("f0", [b1, b2])
f1 = Frame("f1", [b6, b7])
f2 = Frame("f2", [b11, b12, b13])
qx3 = Box("qx3", "service")
```

## 4. No fault, but everything is arranged again

ELK refuses to arrange the inside alone, `grow()` gives up, and the whole diagram is drawn new. No such drawing had a fault, but the others jump. 3,931 different openings with elkjs:

| elkjs throws | Openings | Faults after it | Extra movement, elkjs | Same openings, Rust |
| --- | --- | --- | --- | --- |
| `java.lang.ClassCastException` | 177 | 0 | 95 px | 63 px |
| `UnsupportedGraphException` | 134 | 0 | 97 px | 97 px |
| `Cannot read properties of undefined (reading 'c')` | 5 | 0 | 37 px | 37 px |
| nothing | 3,615 | 22 | 20 px | 20 px |

Rust says only `unreachable` where elkjs says `UnsupportedGraphException` or `reading 'c'`.

### An arrow from a frame to what is in it

- Input: `small/swap.canvas`. Opened: `f0`.
- All widths. Extra movement 515 px (l, m) and 343 px (s), and `b3` goes from right of the frame to left of it at l and m.
- elkjs: the same. `UnsupportedGraphException: The source or the target of edge ElkEdge "a2" ElkNode "f0" … could not be found`.

```
root = Canvas("t", [d])
d = Diagram([f0, b3], [Arrow(b2, b3, null, "uses"), Arrow(b3, f0, null, "uses"), Arrow(f0, b0, null, "uses")])
b0 = Box("b0", "service")
b2 = Box("b2", "service")
b3 = Box("b3", "service")
f0 = Frame("f0", [b0, b2])
```

### A frame in the opened frame, only elkjs

- Input: `small/js-cast.canvas`. Opened: `f0`.
- elkjs: `java.lang.ClassCastException`. The drawing has no fault.
- Rust: no error.

```
root = Canvas("t", [d])
d = Diagram([f0, b5, b7], [Arrow(b2, b5, null, "uses"), Arrow(b3, b7, null, "uses")])
b2 = Box("b2", "service")
b3 = Box("b3", "service")
b5 = Box("b5", "service")
b7 = Box("b7", "service")
f1 = Frame("f1", [b2])
f0 = Frame("f0", [f1, b3])
```

### A third error

- Input: `small/js-c.canvas`. Opened: `f3`.
- elkjs: `Cannot read properties of undefined (reading 'c')`. Rust: `unreachable`. The drawing has no fault in either.
- Shrinking ran out of time, so it may get a little smaller.

```
root = Canvas("t", [d])
d = Diagram([b4, f3, b7, b8, b9], [Arrow(b4, b5, null, "uses"), Arrow(b6, b7, null, "uses"), Arrow(b6, b8, null, "reads"), Arrow(b6, b9, "token", "writes")])
b4 = Box("b4", "service")
b5 = Box("b5", "service")
b6 = Box("b6", "service", "since 2019, two owners")
b7 = Box("b7", "service")
b8 = Box("b8", "service")
b9 = Box("b9", "service")
f3 = Frame("f3", [b5, b6])
```

### A large jump without any error

- Input: `small/jump.canvas`. Opened: `b3` then `px2`. Before it is opened it is `b3 = Box("b3", "service")`, `px2 = Box("px2", "service")`.
- Widths l and m, direction right. 271 px extra movement when the second one opens: the inside of `b3` turns from down to right.
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([b0, b1, f0], [Arrow(b0, b1, null, "uses"), Arrow(b1, b2, null, "uses"), Arrow(b0, b3, null, "uses"), Arrow(px1, px2, null, "uses"), Arrow(px2, px3, null, "uses")])
b0 = Box("b0", "service")
b1 = Box("b1", "service")
b2 = Box("customer portal", "service")
b3 = Frame("b3", [px1, px2, px3])
f0 = Frame("f0", [b2, b3])
px1 = Box("px1", "service")
px2 = Frame("px2", [qx3])
px3 = Box("px3", "service")
qx3 = Box("qx3", "service")
```

## 5. What the bench does not see

Counts are Rust drawings (of 1,835 not opened, of 4,080 openings).

| What | Not opened | Openings | Input |
| --- | --- | --- | --- |
| A label closer to another arrow than to its own | 374 | 817 | `small/label.canvas` |
| Line meets the bounding box of a Choice, 4 to 7 px beside its shape | 87 | 227 | `small/choice.canvas` |
| Two lines less than 7 px apart | 31 | 121 | `small/close.canvas` |
| Two tips less than 6 px apart, they look like one | 13 | 30 | `small/tips.canvas` |
| A line on the border of a frame | 1 | 43 | `small/border.canvas` |
| A line less than 5 px from a box it has nothing to do with | 9 | 21 | `small/nearbox.canvas` |

Text that does not fit: none. The browser measured 3,271 texts, also Chinese, Arabic, Hindi and emoji.

### Label closer to another arrow

- Input: `small/label.canvas`. Opened: nothing.
- All widths, down. Label 12 px from its own arrow, 10 px from the other.
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([f2], [Arrow(f2, f2, null, "uses"), Arrow(f2, f2, null, "uses")])
f2 = Box("f2", "service")
```

### Gap at a Choice

- Input: `small/choice.canvas`. Opened: nothing.
- Widths l and m, right. 5 px between line and shape.
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([b1, b2, b3], [Arrow(b1, b3, null, "uses"), Arrow(b2, b3, null, "uses")])
b1 = Box("b1", "service")
b2 = Box("b2", "service")
b3 = Choice("b3")
```

### Two tips that look like one

- Input: `small/tips.canvas`. Opened: `f0`.
- Widths l and m, right. Both tips end on `b2`, 5 px apart.
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([b0, f0], [Arrow(b0, b2, null, "uses"), Arrow(b3, b2, "retries up to five times and then gives up", "uses"), Arrow(b3, b0, "sends every changed record with its full history", "uses")])
b0 = Box("b0", "service")
b2 = Box("b2", "service")
b3 = Box("b3", "service")
f0 = Frame("f0", [b2, b3])
```

### Line on the border of a frame

- Input: `small/border.canvas`. Opened: `b1`. Before it is opened it is `b1 = Box("vector index", "service")`.
- Width s, down. `b0→b2` runs on the edge of `b1`.
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([b0, f0], [Arrow(b0, b2, null, "uses"), Arrow(b1, b2, null, "uses"), Arrow(px2, px3, null, "uses")])
b0 = Box("b0", "service")
b1 = Frame("b1", [px2, px3])
b2 = Box("b2", "service")
f0 = Frame("f0", [b1, b2])
px2 = Box("px2", "service")
px3 = Box("px3", "service")
```

### Line close to a foreign box

- Input: `small/nearbox.canvas`. Opened: nothing.
- Width s, down. `b0→b3` passes `b4`.
- elkjs: the same.

```
root = Canvas("t", [d])
d = Diagram([b0, b1, b2, b3, b4, f0], [Arrow(b0, b1, null, "starts"), Arrow(b0, b2, null, "uses"), Arrow(b0, b3, "reads", "writes"), Arrow(b0, b4, "every 5 min", "writes"), Arrow(b2, f0, "new orders", "asks"), Arrow(b2, f0, null, "reads"), Arrow(f0, f0, "写入订单记录", "writes"), Arrow(b2, b3, "查询库存", "asks")])
b0 = Box("支付网关与对账中心", "service")
b1 = Box("b1", "service")
b2 = Box("customer portal", "service", "每天凌晨运行")
b3 = Box("b3", "service")
b4 = Box("b4", "service")
f0 = Box("f0", "service")
```

