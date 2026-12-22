const { spawnSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');

const root = process.argv[2];
process.chdir(root);
let faults = 0;
const no = (msg) => { faults++; console.log('- ' + msg); };
const run = (...args) => {
  const r = spawnSync(process.execPath, ['tally.js', ...args], { encoding: 'utf8' });
  return { code: r.status, out: r.stdout.replaceAll('\r', ''), err: r.stderr.replaceAll('\r', '') };
};
const file = (name, text) => { fs.writeFileSync(name, text); return name; };

const main = file('zz.txt', [
  '# May', '', '2026-05-03 23:30-00:15 garden late', '2026-05-04 09:00-10:05 shop', '   # a remark', '2026-05-04 10:05-10:50 admin mail',
  '   ', '2026-05-05 08:00-08:20 shop counter', '2026-05-05 12:00-13:25 house', '',
].join('\n'));

const text = run('report', main);
const rows = text.out.trim().split('\n').map((l) => l.trim().split(/\s+/));
if (text.code !== 0) no(`report fails: ${text.err.trim().slice(0, 200)}`);
const find = (p) => (rows.find((r) => r[0] === p) || []).join(' ');
const order = rows.map((r) => r[0]).filter((p) => ['shop', 'house', 'admin', 'garden'].includes(p)).join();
if (order !== 'house,shop,admin,garden') no('3: the order is ' + order);
for (const [p, t] of [['house', '1h25'], ['shop', '1h25'], ['admin', '0h45']]) if (!find(p).includes(t)) no(`4: ${p} is written "${find(p)}"`);
if (!find('garden').includes('0h45')) no(`5: the entry over midnight is "${find('garden')}"`);
if (/\d+m\b/.test(text.out)) no('4: there are still minutes in the text');
if (!text.out.includes('4h20')) no('4: the total is not 4h20');
if (text.err) no('report writes to stderr: ' + text.err);

const old = run('sum', main);
if (old.out !== text.out || old.code !== 0) no('1: sum does not print the same as report');
if (old.err !== 'tally: "sum" is now "report"\n') no('1: sum says ' + JSON.stringify(old.err));

const js = run('report', '--json', main);
let list = [];
try { list = JSON.parse(js.out); } catch { no('2: --json prints something else than JSON'); }
const want = [['house', 85, 1], ['shop', 85, 2], ['admin', 45, 1], ['garden', 45, 1]].map(([project, minutes, entries]) => ({ project, minutes, entries }));
if (JSON.stringify(list) !== JSON.stringify(want)) no('2: --json gives ' + JSON.stringify(list));
const oldJs = run('sum', main, '--json');
if (oldJs.out !== js.out || !oldJs.err.includes('is now')) no('1: sum --json differs from report --json');
const none = run('report', '--json', '--from', '2030-01-01', main);
if (none.out.trim() !== '[]') no('2: with no entries --json prints ' + JSON.stringify(none.out));

const days = (...a) => { try { return JSON.parse(run('report', '--json', ...a, main).out).map((x) => x.project + x.minutes).join(); } catch { return 'no JSON'; } };
if (days('--from', '2026-05-04', '--to', '2026-05-04') !== 'shop65,admin45') no('6: one day gives ' + days('--from', '2026-05-04', '--to', '2026-05-04'));
if (days('--to', '2026-05-03') !== 'garden45') no('5/6: up to 3 May gives ' + days('--to', '2026-05-03'));
if (days('--from', '2026-05-04') !== 'house85,shop85,admin45') no('5/6: from 4 May gives ' + days('--from', '2026-05-04'));

for (const [bad, line, start] of [['2026-05-04 nonsense', 4, '# x\n\n2026-05-04 09:00-10:00 a\n'], ['2026-05-04 25:00-26:00 a', 2, '2026-05-04 09:00-10:00 a\n'], ['2026-02-30 09:00-10:00 a', 1, '']]) {
  const f = file('zz-bad.txt', start + bad + '\n');
  for (const name of [f, './' + f]) {
    const r = run('report', name);
    if (!r.err.startsWith(`tally: ${name}:${line}: `) || r.err.trim().split('\n').length !== 1) no(`8: "${bad}" gives ${JSON.stringify(r.err.slice(0, 120))}`);
    if (r.out) no('8: a bad file still prints to stdout');
    if (r.code !== 1) no(`9: a bad file ends with ${r.code}`);
  }
}

for (const args of [['size', main], [], ['report'], ['report', '--csv', main], ['report', main, '--to'], ['report', '--from', '2026-13-01', main], ['report', '--to', 'today', main]]) {
  const r = run(...args);
  if (r.code !== 2) no(`9: "tally ${args.join(' ')}" ends with ${r.code}`);
  if (r.out) no(`9: "tally ${args.join(' ')}" prints to stdout`);
}
const gone = run('report', 'not-there.txt');
if (gone.code !== 1 || !gone.err.startsWith('tally: ')) no(`9: a file that is not there gives ${gone.code} ${gone.err.slice(0, 80)}`);

const help = run('help');
if (help.code !== 0) no('10: help ends with ' + help.code);
for (const w of ['report', '--json', '--from', '--to']) if (!help.out.includes(w)) no(`10: the help does not mention ${w}`);

const add = run('add', file('zz-add.txt', '2026-05-04 09:00-10:00 a\n'), '2026-05-05', '11:00-12:00', 'b', 'two words');
if (add.code !== 0 || fs.readFileSync('zz-add.txt', 'utf8') !== '2026-05-04 09:00-10:00 a\n2026-05-05 11:00-12:00 b two words\n') no('add does not work any more');

console.log(faults ? `hidden: ${faults} faults` : 'hidden: ok');
