/* Downstream D2 prototype: shell, synthetic demo data, page behaviour and the two authored motions.
   Design reference only, not product code. No framework, no build step. */
(() => {
'use strict';
const P = new URLSearchParams(location.search);
const STATE = P.get('state') || '';
const root = document.documentElement;

/* ---------- theme: dark default, follows the system, toggle overrides and is remembered ---------- */
const forced = P.get('theme');
const stored = (() => { try { return localStorage.getItem('ds-theme'); } catch { return null; } })();
const pick = forced === 'light' || forced === 'dark' ? forced : stored;
if (pick) root.dataset.theme = pick;
const effectiveTheme = () => root.dataset.theme || (matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark');
const syncTheme = () => {
  const t = effectiveTheme();
  root.classList.toggle('theme-dark', t === 'dark');
  root.classList.toggle('theme-light', t === 'light');
  document.querySelectorAll('[data-theme-toggle]').forEach(b => b.setAttribute('aria-label', t === 'dark' ? 'Switch to the light theme' : 'Switch to the dark theme'));
};
syncTheme();
matchMedia('(prefers-color-scheme: light)').addEventListener('change', syncTheme);
const toggleTheme = () => {
  const next = effectiveTheme() === 'dark' ? 'light' : 'dark';
  root.dataset.theme = next;
  try { localStorage.setItem('ds-theme', next); } catch { /* private mode: the toggle still works for this page */ }
  syncTheme();
};
/* links keep a forced theme so a light walk-through stays light */
const href = page => forced ? `${page}?theme=${forced}` : page;

/* ---------- helpers ---------- */
const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const esc = s => String(s).replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
const wrap = s => esc(s).replace(/([._-])/g, '$1<wbr>'); /* release names wrap at dots, never get cut */
const st = (kind, word) => `<span class="st ${kind}">${word}</span>`;
const gb = n => `${n.toFixed(1)} GB`;
const reduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
const phone = () => matchMedia('(max-width: 759px)').matches;
const band = (pct, running) => {
  const p = Math.round(pct * 1000) / 10;
  const steps = running ? [p / 3, p / 3, p / 3] : [p / 2, p / 2];
  return `<div class="band" role="img" aria-label="${Math.round(pct * 100)} percent${running ? '' : ', not running'}">${steps.map((w, i) => `<i class="f${i + 1}" style="width:${w}%"></i>`).join('')}</div>`;
};
const I = {
  search: '<svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="6.5"/><path d="M16 16l4.5 4.5"/></svg>',
  queue: '<svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4v11m0 0l-4.5-4.5M12 15l4.5-4.5M5 19.5h14"/></svg>',
  history: '<svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="8"/><path d="M12 7.5V12l3 2"/></svg>',
  settings: '<svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h9m4 0h3M4 12h3m4 0h9M4 17h11m4 0h1"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="12" r="2"/><circle cx="17" cy="17" r="2"/></svg>',
  plus: '<svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg>',
  pause: '<svg width="18" height="18" viewBox="0 0 24 24" stroke-width="2" aria-hidden="true"><path d="M9 6v12M15 6v12"/></svg>',
  play: '<svg width="18" height="18" viewBox="0 0 24 24" stroke-width="2" aria-hidden="true"><path d="M8 5.5v13l10.5-6.5z"/></svg>',
  up: '<svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 15l6-6 6 6"/></svg>',
  down: '<svg width="14" height="14" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 9l6 6 6-6"/></svg>',
  close: '<svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18"/></svg>',
  back: '<svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><path d="M15 6l-6 6 6 6"/></svg>',
  moon: '<svg class="moon" width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><path d="M19 14.5A7.5 7.5 0 0 1 9.5 5a7.5 7.5 0 1 0 9.5 9.5z"/></svg>',
  sun: '<svg class="sun" width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 3v2m0 14v2M3 12h2m14 0h2M5.6 5.6l1.4 1.4m10 10l1.4 1.4M5.6 18.4L7 17M17 7l1.4-1.4"/></svg>',
  eye: '<svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z"/><circle cx="12" cy="12" r="2.5"/></svg>',
};
const big = svg => svg.replace('width="16" height="16"', 'width="22" height="22"');
I.searchL = big(I.search); I.queueL = big(I.queue); I.historyL = big(I.history); I.settingsL = big(I.settings);

/* ---------- synthetic demo data (open movies and Linux images) ---------- */
const INDEXERS = ['Northwind', 'Harbor', 'Lumen', 'Quill'];
const R = (n, cat, res, src, codec, tags, size, age, idx, grabs, st) => ({ n, cat, res, src, codec, tags, size, age, idx, grabs, st });
const RESULTS = [
  R('Sintel.2010.2160p.WEB-DL.DTS-HD.x264-BLENDER', 'Movies', '2160p', 'WEB-DL', 'x264', 'WEB-DL · DTS-HD · x264', 6.4, 3, ['Northwind', 'Harbor', 'Lumen'], 412, 'run'),
  R('Sintel.2010.2160p.BluRay.REMUX.AVC-OPEN', 'Movies', '2160p', 'Remux', 'AVC', 'BluRay · Remux · AVC', 7.9, 12, ['Northwind', 'Harbor'], 268, null),
  R('Sintel.2010.2160p.UHD.BluRay.x264-MANGO', 'Movies', '2160p', 'BluRay', 'x264', 'BluRay · x264', 5.1, 41, ['Northwind', 'Harbor', 'Lumen'], 530, 'done'),
  R('Sintel.2010.Remastered.2160p.WEB.H264-ORANGE', 'Movies', '2160p', 'WEB-DL', 'AVC', 'WEB · H264', 4.7, 88, ['Lumen'], 74, null),
  R('Sintel.2010.2160p.HDR.WEB-DL.AAC-DURIAN', 'Movies', '2160p', 'WEB-DL', '', 'WEB-DL · HDR · AAC', 3.9, 120, ['Northwind', 'Harbor'], 133, null),
  R('Sintel.The.Making.Of.2010.2160p.WEB-DL-PEACH', 'Movies', '2160p', 'WEB-DL', '', 'WEB-DL', 2.2, 203, ['Harbor'], 41, null),
  R('Sintel.2010.2160p.WEB-DL.FLAC.x264-GOOSEBERRY', 'Movies', '2160p', 'WEB-DL', 'x264', 'WEB-DL · FLAC · x264', 6.9, 240, ['Northwind', 'Lumen'], 96, null),
  R('Sintel.2010.Open.Movie.2160p.BluRay.DTS-APRICOT', 'Movies', '2160p', 'BluRay', '', 'BluRay · DTS', 7.2, 311, ['Northwind', 'Harbor', 'Lumen'], 188, null),
  R('Sintel.2010.2160p.WEBRip.AAC.x264-CAMINANDES', 'Movies', '2160p', 'WEBRip', 'x264', 'WEBRip · AAC · x264', 3.1, 438, ['Lumen'], 22, null),
  R('Sintel.Behind.The.Scenes.S01E02.2160p.WEB-DL.x264-PEACH', 'TV', '2160p', 'WEB-DL', 'x264', 'WEB-DL · x264 · S01E02', 1.1, 9, ['Harbor'], 17, null),
  R('Sintel.Behind.The.Scenes.S01E01.2160p.WEB-DL.x264-PEACH', 'TV', '2160p', 'WEB-DL', 'x264', 'WEB-DL · x264 · S01E01', 1.0, 9, ['Harbor'], 23, null),
  R('Sintel.2010.2160p.BluRay.HEVC.10bit-CHARGE', 'Movies', '2160p', 'BluRay', 'HEVC', 'BluRay · HEVC · 10 bit', 4.4, 20, ['Northwind', 'Harbor'], 301, null),
  R('Sintel.2010.2160p.WEB-DL.DDP5.1.HEVC-SPRITE', 'Movies', '2160p', 'WEB-DL', 'HEVC', 'WEB-DL · DDP 5.1 · HEVC', 3.6, 55, ['Lumen'], 64, null),
  R('Sintel.2010.2160p.Remux.HEVC.Atmos-WING', 'Movies', '2160p', 'Remux', 'HEVC', 'Remux · HEVC · Atmos', 18.2, 70, ['Northwind'], 39, null),
  R('Sintel.2010.1080p.BluRay.x264-MANGO', 'Movies', '1080p', 'BluRay', 'x264', 'BluRay · x264', 2.1, 41, ['Northwind', 'Harbor', 'Lumen'], 702, null),
  R('Sintel.2010.1080p.WEB-DL.AAC.x264-BLENDER', 'Movies', '1080p', 'WEB-DL', 'x264', 'WEB-DL · AAC · x264', 1.4, 3, ['Northwind', 'Harbor'], 155, null),
];
RESULTS.forEach((r, i) => { r.id = i; r.rank = i; });

const J = o => Object.assign({ pct: 0, left: 0, line: '' }, o);
const JOBS = [
  J({ id: 'sintel', title: 'Sintel', n: 'Sintel.2010.2160p.WEB-DL.DTS-HD.x264-BLENDER', cat: 'Movies', state: 'downloading', pct: .64, size: 6.4, left: 2.3, speed: '42.6 MB/s', eta: '4 min left' }),
  J({ id: 'tos', title: 'Tears of Steel', n: 'Tears.of.Steel.2012.2160p.BluRay.x264-MANGO', cat: 'Movies', state: 'repairing', pct: .39, size: 11.2, line: '12 of 31 blocks' }),
  J({ id: 'bbb', title: 'Big Buck Bunny', n: 'Big.Buck.Bunny.2008.1080p.BluRay.x264-PEACH', cat: 'Movies', state: 'extracting', pct: .8, size: 3.4, line: '4 of 5 archives' }),
  J({ id: 'cosmos', title: 'Cosmos Laundromat', n: 'Cosmos.Laundromat.2015.2160p.BluRay.REMUX.AVC-GOOSEBERRY', cat: 'Movies', state: 'queued', size: 25.9, left: 25.9 }),
  J({ id: 'ed', title: 'Elephants Dream', n: 'Elephants.Dream.2006.1080p.BluRay-ORANGE', cat: 'Movies', state: 'paused', pct: .22, size: 4.1, left: 3.2 }),
];
const QUEUE = { paused: STATE === 'paused' || STATE === 'diskfull' };
if (STATE === 'engine') JOBS[4].reason = 'The folder of this job was removed from the disk.';
if (STATE === 'empty' && root.dataset.page === 'queue') JOBS.length = 0;
/* releases grabbed in this tab join the queue on every page */
const grabbed = (() => { try { return JSON.parse(sessionStorage.getItem('ds-grabbed') || '[]'); } catch { return []; } })();
grabbed.forEach(g => { if (!JOBS.some(j => j.n === g.n)) JOBS.push(J({ id: 'g' + JOBS.length, title: g.n.split(/[.]\d{4}[.]/)[0].replace(/[.]/g, ' '), n: g.n, cat: g.cat, state: 'queued', size: g.size, left: g.size })); });
const saveGrab = r => { grabbed.push({ n: r.n, cat: r.cat, size: r.size }); try { sessionStorage.setItem('ds-grabbed', JSON.stringify(grabbed)); } catch { /* the in-page state still updates */ } };
RESULTS.forEach(r => { if (grabbed.some(g => g.n === r.n)) r.st = 'queued'; });

const ACTIVE = ['downloading', 'verifying', 'repairing', 'extracting', 'cleaning'];
const totals = () => ({
  active: JOBS.filter(j => ACTIVE.includes(j.state)).length,
  waiting: JOBS.filter(j => j.state === 'queued' || j.state === 'paused').length,
  left: JOBS.reduce((s, j) => s + j.left, 0),
});
const jobState = j => {
  if (j.state === 'downloading') return QUEUE.paused ? ['wait', 'Waiting'] : ['run', 'Downloading'];
  if (ACTIVE.includes(j.state)) return ['run', j.state[0].toUpperCase() + j.state.slice(1)];
  if (j.state === 'paused') return ['paused', 'Paused'];
  return ['idle', 'Queued'];
};
const running = j => STATE !== 'offline' && ACTIVE.includes(j.state) && !(j.state === 'downloading' && QUEUE.paused);
const jobLine = (j, pos) => {
  if (j.state === 'downloading') return QUEUE.paused ? `${Math.round(j.pct * 100)}% · ${gb(j.size - j.left)} of ${gb(j.size)} · resumes with the queue` : `${Math.round(j.pct * 100)}% · ${gb(j.size - j.left)} of ${gb(j.size)} · ${j.speed} · ${j.eta}`;
  if (j.state === 'paused') return `${Math.round(j.pct * 100)}% · ${gb(j.size - j.left)} of ${gb(j.size)}${j.reason ? ' · paused by Downstream' : ''}`;
  if (j.state === 'queued') { const ahead = JOBS.slice(0, pos).filter(x => x.state === 'queued').length; return `${gb(j.size)} · ${ahead === 0 ? 'next in line' : `${ahead + 1}${['st', 'nd', 'rd'][ahead] || 'th'} in line`}`; }
  return `${j.line} · ${gb(j.size)}`;
};

/* per-job detail: stages, servers, files with segment strips (40 cells per file), log */
const STAGES = ['Queued', 'Downloading', 'Verifying', 'Repairing', 'Extracting', 'Cleaning', 'Completed'];
const cells = s => s.replace(/(\D)(\d+)/g, (_, c, n) => c.repeat(+n));
const F = (n, size, strip, kind, word) => ({ n, size, strip: cells(strip), kind, word });
const DETAIL = {
  sintel: { stage: 1, stageNote: '64% · 4 min left', took: ['0 s'], facts: [['Downloaded', '4.1 of 6.4 GB'], ['Speed', '42.6 MB/s'], ['Left', '4 min'], ['Category', 'Movies']],
    servers: [['Skerry News', 'priority 0', 3904, 98.9], ['Tideway Block', 'backup, priority 1', 43, 1.1]], missing: 'No article is missing on every server so far.', par: '1 of 17 par2 files fetched (the index). 16 recovery volumes held back until a repair needs them.',
    files: [F('sintel.part01.rar', '400 MB', 'p40', 'done', 'Downloaded'), F('sintel.part02.rar', '400 MB', 'p31b3p6', 'done', 'Downloaded'), F('sintel.part03.rar', '400 MB', 'p40', 'done', 'Downloaded'), F('sintel.part04.rar', '400 MB', 'p40', 'done', 'Downloaded'), F('sintel.part05.rar', '400 MB', 'p22x4-14', 'run', 'Downloading 62%'), F('sintel.part06.rar', '400 MB', 'p8x3-29', 'run', 'Downloading 24%'), F('sintel.part07.rar', '400 MB', '-40', 'idle', 'Queued'), F('sintel.par2', '48 KB', 'p40', 'done', 'Index fetched'), F('sintel.vol000+16.par2', '256 MB', '-40', 'idle', 'Held back')],
    log: [['21:02', 'Added from search: Northwind, 3 sources.'], ['21:02', 'Downloading with 20 connections on Skerry News.'], ['21:05', 'Fetched 43 articles from backup server Tideway Block after Skerry News did not have them.']] },
  tos: { stage: 3, stageNote: '12 of 31 blocks', took: ['0 s', '14 min', '1 min'], facts: [['Stage', 'Repairing'], ['Blocks', '12 of 31'], ['Size', '11.2 GB'], ['Category', 'Movies']],
    servers: [['Skerry News', 'priority 0', 4812, 99.2], ['Tideway Block', 'backup, priority 1', 37, 0.8]], missing: '6 articles are missing on every server. par2 is repairing them.', par: '2 of 9 recovery volumes fetched for the repair, 7 held back.',
    files: [F('tos.part01.rar', '1.0 GB', 'p40', 'done', 'Verified'), F('tos.part02.rar', '1.0 GB', 'p17b3p20', 'done', 'Verified'), F('tos.part07.rar', '1.0 GB', 'p8m3p11x2p16', 'run', 'Repairing 3 blocks'), F('tos.part11.rar', '1.0 GB', 'p12m3p13b2p10', 'wait', '3 blocks to repair'), F('tos.vol031+32.par2', '64 MB', 'p40', 'done', 'Fetched for repair')],
    log: [['20:31', 'Added from search: Harbor.'], ['20:45', 'Download finished. 37 articles came from Tideway Block.'], ['20:46', 'Verify found 6 damaged blocks. Fetching 2 recovery volumes.'], ['20:47', 'Repairing with 31 recovery blocks.']] },
  bbb: { stage: 4, stageNote: '4 of 5 archives', took: ['0 s', '2 min', '20 s', 'skipped'], facts: [['Stage', 'Extracting'], ['Archives', '4 of 5'], ['Size', '3.4 GB'], ['Category', 'Movies']],
    servers: [['Skerry News', 'priority 0', 2160, 100]], missing: 'Nothing was missing.', par: 'No repair was needed. 12 recovery volumes were never downloaded.',
    files: [F('bbb.part1.rar', '700 MB', 'p40', 'done', 'Extracted'), F('bbb.part2.rar', '700 MB', 'p40', 'done', 'Extracted'), F('bbb.part3.rar', '700 MB', 'p40', 'done', 'Extracted'), F('bbb.part4.rar', '700 MB', 'p40', 'done', 'Extracted'), F('bbb.part5.rar', '600 MB', 'p40', 'run', 'Extracting')],
    log: [['20:58', 'Added by URL.'], ['21:00', 'Download finished.'], ['21:01', 'Verified, no repair needed.']] },
  cosmos: { stage: 0, stageNote: 'Next in line', took: [], facts: [['Size', '25.9 GB'], ['Files', '66'], ['Position', 'Next'], ['Category', 'Movies']],
    servers: [], missing: '', par: '',
    files: [F('cosmos.part01.rar', '400 MB', '-40', 'idle', 'Queued'), F('cosmos.part02.rar', '400 MB', '-40', 'idle', 'Queued'), F('cosmos.par2', '52 KB', '-40', 'idle', 'Queued')],
    log: [['21:10', 'Added from search: Northwind.']] },
  ed: { stage: 1, stageNote: 'Paused at 22%', took: ['0 s'], facts: [['Downloaded', '0.9 of 4.1 GB'], ['Speed', 'Paused'], ['Left', '3.2 GB'], ['Category', 'Movies']],
    servers: [['Skerry News', 'priority 0', 980, 100]], missing: 'Nothing is missing so far.', par: '1 of 11 par2 files fetched, 10 held back.',
    files: [F('ed.part01.rar', '500 MB', 'p40', 'done', 'Downloaded'), F('ed.part02.rar', '500 MB', 'p30-10', 'paused', 'Paused 75%'), F('ed.part03.rar', '500 MB', '-40', 'idle', 'Queued')],
    log: [['19:40', 'Added from the watch folder.'], ['19:52', 'Paused by you.']] },
};
const HISTORY = [
  { id: 'spring', title: 'Spring', n: 'Spring.2019.2160p.WEB-DL.DDP5.1.x264-BLENDER', cat: 'Movies', size: 5.2, when: 'Today 20:41', took: '18 min', ok: false, failedAt: 3,
    reason: 'Repair failed: needs 140 more recovery blocks, none left on any server.', did: 'Downstream fetched all 9 recovery volumes from both servers first.', retry: ['Retry download', 'Retry repair'],
    raw: 'par2 repair: Repair is required.\n140 more recovery blocks are needed.\nRepair is not possible.', stages: ['0 s', '11 min', '1 min', '6 min'] },
  { id: 'sintel-mango', title: 'Sintel', n: 'Sintel.2010.2160p.UHD.BluRay.x264-MANGO', cat: 'Movies', size: 5.1, when: 'Today 19:58', took: '11 min', ok: true, path: '/media/movies/Sintel (2010)', speed: '38.0 MB/s', stages: ['0 s', '9 min', '40 s', 'skipped', '1 min', '4 s'] },
  { id: 'agent', title: 'Agent 327', n: 'Agent.327.Operation.Barbershop.2017.1080p.WEB-DL-BLENDER', cat: 'Movies', size: 0.9, when: 'Today 18:12', took: '3 min', ok: false, failedAt: 4,
    reason: 'Extract failed: the archive needs a password.', did: 'The download and the repair worked; the files are still in the incomplete folder.', retry: ['Retry extract'],
    raw: 'unrar: agent327.part1.rar\nThe specified password is incorrect.', stages: ['0 s', '2 min', '12 s', 'skipped'] },
  { id: 'ubuntu', title: 'Ubuntu 24.04.1', n: 'ubuntu-24.04.1-desktop-amd64', cat: 'Software', size: 5.8, when: 'Today 16:30', took: '4 min', ok: true, path: '/media/software/ubuntu-24.04.1-desktop-amd64', speed: '41.2 MB/s', stages: ['0 s', '3 min', '20 s', 'skipped', '30 s', '2 s'] },
  { id: 'hero', title: 'Hero', n: 'Hero.2018.2160p.WEB-DL.x264-BLENDER', cat: 'Movies', size: 3.0, when: 'Yesterday 22:05', took: '9 min', ok: false, failedAt: 3,
    reason: 'Repair failed: 2,113 articles are damaged on every server, more than the recovery files can repair.', did: 'Downstream tried both servers for every damaged article.', retry: [],
    hint: 'A retry would fail the same way, so none is offered. Grab the release again from Search, or delete this entry.', raw: 'par2 repair: 2113 damaged blocks, 400 recovery blocks available.\nRepair is not possible.', stages: ['0 s', '7 min', '50 s', '1 min'] },
  { id: 'caminandes', title: 'Caminandes: Llamigos', n: 'Caminandes.Llamigos.2016.1080p.WEB-DL-BLENDER', cat: 'Movies', size: 0.6, when: 'Yesterday 21:40', took: '1 min', ok: true, path: '/media/movies/Caminandes Llamigos (2016)', speed: '40.1 MB/s', stages: ['0 s', '50 s', '5 s', 'skipped', '8 s', '1 s'] },
  { id: 'debian', title: 'Debian 12.8.0', n: 'debian-12.8.0-amd64-DVD-1', cat: 'Software', size: 3.7, when: 'Yesterday 19:02', took: '3 min', ok: true, path: '/media/software/debian-12.8.0-amd64-DVD-1', speed: '39.4 MB/s', stages: ['0 s', '2 min', '15 s', 'skipped', '20 s', '1 s'] },
  { id: 'fedora', title: 'Fedora Workstation 41', n: 'Fedora-Workstation-Live-x86_64-41', cat: 'Software', size: 2.2, when: '24 Nov 18:20', took: '2 min', ok: true, path: '/media/software/Fedora-Workstation-Live-x86_64-41', speed: '37.7 MB/s', stages: ['0 s', '1 min', '10 s', 'skipped', '12 s', '1 s'] },
  { id: 'coffee', title: 'Coffee Run', n: 'Coffee.Run.2020.1080p.WEB-DL-BLENDER', cat: 'Movies', size: 0.4, when: '23 Nov 20:11', took: '1 min', ok: true, path: '/media/movies/Coffee Run (2020)', speed: '35.0 MB/s', stages: ['0 s', '30 s', '4 s', 'skipped', '5 s', '1 s'] },
  { id: 'charge', title: 'Charge', n: 'Charge.2022.2160p.WEB-DL.x264-BLENDER', cat: 'Movies', size: 2.6, when: '22 Nov 21:47', took: '2 min', ok: true, path: '/media/movies/Charge (2022)', speed: '40.8 MB/s', stages: ['0 s', '1 min', '12 s', 'skipped', '15 s', '1 s'] },
];

/* ---------- shell: bar, offline banner, run bar, queue sheet, phone tab bar ---------- */
const page = root.dataset.page;
const solo = page === 'login' || page === 'onboarding' || page === 'start';
const live = document.createElement('div');
live.className = 'sr'; live.setAttribute('aria-live', 'polite');
const announce = msg => { live.textContent = ''; requestAnimationFrame(() => { live.textContent = msg; }); };
const OFFLINE = STATE === 'offline';

const themeBtn = cls => `<button class="iconbtn ${cls || ''}" type="button" data-theme-toggle>${I.moon}${I.sun}</button>`;
function shell() {
  const t = totals();
  const nav = [['index.html', 'search', 'Search', ''], ['queue.html', 'queue', 'Queue', t.active ? `<span class="count${OFFLINE ? ' plain' : ''}" aria-label="${t.active} ${OFFLINE ? 'active when last seen' : 'running'}">${t.active}</span>` : ''],
    ['history.html', 'history', 'History', '<span class="count plain" aria-label="1 new failure">1</span>'], ['settings.html', 'settings', 'Settings', '']];
  const links = big => nav.map(([h, k, w, c]) => `<a href="${href(h)}"${k === page ? ' aria-current="page"' : ''}>${I[big ? k + 'L' : k]}${big ? `<span>${w}</span>` : w}${c}</a>`).join('');
  document.body.insertAdjacentHTML('afterbegin', `<a class="skip" href="#main">Skip to content</a>
<header class="bar"><a class="brand" href="${href('index.html')}">Downstream</a>
  <nav class="nav" aria-label="Sections">${links(false)}</nav>
  <div class="sys"><span class="free"><b>1.82 TB</b> free</span>${OFFLINE ? st('fail conn', 'Offline') : st('done conn', 'Connected')}
    ${themeBtn()}<button class="btn sm out addbtn" type="button" data-add aria-label="Add NZB">${I.plus}<span class="lbl">Add NZB</span></button></div>
</header>${OFFLINE ? `<div class="banner" role="status"><span class="st fail">Can't reach Downstream</span><span>Retrying every few seconds. What you see is from 21:42 and stays read-only until it is back.</span></div>` : ''}`);
  document.body.insertAdjacentHTML('beforeend', `<div class="scrim" data-close></div>
<section class="sheet" id="sheet" role="dialog" aria-modal="true" aria-labelledby="sheet-h"><div class="in" data-live></div></section>
<footer class="runbar" id="runbar" aria-label="Current download" data-live></footer>
<nav class="tabbar" aria-label="Sections">${links(true)}</nav>`);
  renderRunbar();
}
function renderRunbar(tickSum) {
  const rb = $('#runbar'); if (!rb) return;
  const t = totals();
  const cur = JOBS.find(j => j.state === 'downloading') || JOBS.find(j => ACTIVE.includes(j.state));
  const sum = `<div class="sum"><span class="${tickSum ? 'tick' : ''}"><b>${t.active} active · ${t.waiting} waiting</b></span><small>${gb(t.left)} left</small></div>`;
  const opener = page === 'queue' ? '' : `<button class="btn out opener" type="button" aria-expanded="false" aria-controls="sheet"><span class="lbl">Open queue</span>${I.up}<span class="sr">Open the queue</span></button>`;
  const pauseBtn = `<button class="btn pause" type="button" data-pause aria-label="${QUEUE.paused ? 'Resume all downloads' : 'Pause all downloads'}">${QUEUE.paused ? I.play : I.pause}</button>`;
  if (!cur) {
    rb.innerHTML = `${pauseBtn}<div class="state">${st('idle', 'Nothing running')}<small>Queue is empty</small></div>
      <div class="now"><div class="n">Grab something in Search, or add an NZB.</div><small class="phone-line" hidden>Queue is empty</small></div><div class="speed"></div>${sum}${opener}`;
    return;
  }
  const r = running(cur);
  if (OFFLINE) {
    rb.innerHTML = `${pauseBtn}<div class="state">${st('idle', 'Last seen 21:42')}<small>Connection lost</small></div>
    <div class="now"><div class="n">${wrap(cur.n)}</div>${band(cur.pct, false)}<small class="phone-line" hidden>Last seen 21:42 · connection lost</small></div>
    <div class="speed"><b>Unknown</b><small>until Downstream answers</small></div>${sum}${opener}`;
    return;
  }
  const warn = STATE === 'loginfail' ? `<div class="warn" role="status">${st('wait', 'Login to Tideway Block failed')}<span>Downloads use your other servers.</span><a class="link" href="${href('settings.html')}#servers">Check the server</a></div>`
    : STATE === 'diskfull' ? `<div class="warn" role="alert">${st('fail', 'Disk almost full')}<span>Downloads are paused: only 1.2 GB is free on /downloads/incomplete, and the current job needs about 8 GB.</span><button class="btn sm" type="button" data-pause>Resume</button></div>` : '';
  const [k, w] = QUEUE.paused ? ['paused', 'Paused'] : jobState(cur);
  const sub = QUEUE.paused ? 'All downloads' : cur.state === 'downloading' ? `${Math.round(cur.pct * 100)}% · ${cur.eta}` : cur.line;
  rb.innerHTML = `${pauseBtn}
  <div class="state">${st(k, w)}<small>${sub}</small></div>
  <div class="now"><div class="n">${wrap(cur.n)}</div>${band(cur.pct, r)}<small class="phone-line" hidden>${w} · ${sub}</small></div>
  <div class="speed"><b>${QUEUE.paused ? '0 MB/s' : cur.speed}</b><small>${QUEUE.paused ? 'Paused at 21:40' : 'Queue done in 18 min'}</small></div>
  ${sum}${opener}${warn}`;
}

/* ---------- the queue sheet: pulls up out of the run bar ---------- */
let sheetReturn = null;
function sheetHTML(mode) {
  const t = totals();
  const add = mode === 'add' ? `<form class="add" data-addform aria-label="Add NZB">
    <div class="dropzone"><div><h2>Drop NZB files here</h2><p>Several at once are fine.</p></div><label class="btn out">Choose files<input class="sr" type="file" accept=".nzb,.gz" multiple></label></div>
    <div class="stack"><div class="f"><label for="addurl">Or paste a link to an NZB</label><input class="input" id="addurl" placeholder="https://indexer.example/getnzb/…" autocomplete="off"><span class="help">A link from your indexer usually includes your key; Downstream never shows it again.</span></div>
      <div class="f"><label for="addcat">Category</label><span class="selectwrap"><select class="select" id="addcat"><option>Guess from the name</option><option>Movies</option><option>TV</option><option>Software</option><option>Default</option></select>${I.down}</span></div>
      <label class="check"><input type="checkbox"> Add paused</label><div><button class="btn pri" type="submit">Add to queue</button></div></div></form>` : '';
  return `<div class="hd"><div><h2 id="sheet-h" tabindex="-1">${mode === 'add' ? 'Add NZB' : 'Queue'}</h2></div>
    <div class="acts"><span class="mute" style="font-size:13.5px">${t.active} active · ${t.waiting} waiting · ${gb(t.left)} left</span>
    <a class="btn sm out" href="${href('queue.html')}">Job details</a><button class="iconbtn" type="button" data-close aria-label="Close">${I.close}</button></div></div>
    ${add}${JOBS.length ? JOBS.map((j, i) => jobRow(j, i, true)).join('') : '<p class="mute">The queue is empty.</p>'}`;
}
function openSheet(mode = 'queue', from) {
  const sh = $('#sheet');
  sheetReturn = from || document.activeElement;
  $('.in', sh).innerHTML = sheetHTML(mode);
  document.body.classList.add('sheet-open');
  $$('.bar, #main, .tabbar, .banner').forEach(el => { el.inert = true; });
  $$('.opener').forEach(b => { b.setAttribute('aria-expanded', 'true'); $('.lbl', b).textContent = 'Close queue'; });
  const h = $('#sheet-h'); const focus = mode === 'add' ? $('#addurl') : h;
  setTimeout(() => requestAnimationFrame(() => focus && focus.focus({ preventScroll: true })), reduced() ? 0 : 120);
}
function closeSheet() {
  if (!document.body.classList.contains('sheet-open')) return;
  document.body.classList.remove('sheet-open');
  $$('.bar, #main, .tabbar, .banner').forEach(el => { el.inert = false; });
  $$('.opener').forEach(b => { b.setAttribute('aria-expanded', 'false'); $('.lbl', b).textContent = 'Open queue'; });
  if (sheetReturn && sheetReturn.isConnected) sheetReturn.focus({ preventScroll: true });
}

/* ---------- queue rows and job detail ---------- */
function jobRow(j, i, inSheet) {
  const [k, w] = jobState(j);
  const r = running(j);
  const canPause = j.state !== 'cleaning';
  const target = inSheet ? `href="${href('queue.html')}${forced ? '&' : '?'}job=${j.id}"` : `href="#job-${j.id}" data-job="${j.id}"`;
  return `<div class="job${j.state === 'paused' ? ' muted' : ''}" data-row="${j.id}">
    <div><div class="n">${wrap(j.n)}</div>${j.state === 'queued' ? '' : band(j.pct, r)}<div class="line">${st(k, w)}<span>${jobLine(j, i)}</span><span>${j.cat}</span></div>
    ${j.reason ? `<div class="line" style="margin-top:4px;color:var(--fg2)">${esc(j.reason)}</div>` : ''}</div>
    <a class="open" ${target} aria-label="Details for ${esc(j.title)}"></a>
    <div class="tools">${canPause ? `<button class="iconbtn" type="button" data-jobpause="${j.id}" aria-label="${j.state === 'paused' ? 'Resume' : 'Pause'} ${esc(j.title)}">${j.state === 'paused' ? I.play : I.pause}</button>` : ''}</div></div>`;
}
const routeHTML = (stage, note, took, opts = {}) => `<ol class="route" aria-label="Stages">${STAGES.map((s, i) => {
  if (opts.failedAt === i) return `<li class="failed">${s}<span>failed</span></li>`;
  if (i < stage || opts.done) return `<li class="past">${s}<span>${took[i] || ''}</span></li>`;
  if (i === stage && !opts.failedAt) {
    return `<li class="now" aria-current="step"><b class="fill${opts.running ? ' run' : ''}" style="width:${opts.pct * 100}%"></b>${s}<span>${note}</span></li>`;
  }
  return `<li>${s}</li>`;
}).join('')}</ol>`;
const filesHTML = d => `<div class="files"><div class="legend" style="margin-bottom:8px"><span style="--k:var(--mid)">Skerry News</span><span style="--k:var(--far)">Tideway Block (backup)</span><span style="--k:var(--frost)">working on now</span><span style="--k:var(--wait)">missing, being repaired</span><span style="--k:var(--line)">not yet</span></div>
  ${d.files.map(f => `<div class="file"><span class="n">${wrap(f.n)}</span><span class="seg" role="img" aria-label="${f.word}">${[...f.strip].map(c => `<i${c === '-' ? '' : ` class="${c}"`}></i>`).join('')}</span><span class="num">${f.size}</span>${st(f.kind, f.word)}</div>`).join('')}</div>`;
const logHTML = d => `<ol class="log">${d.log.map(([t, m]) => `<li><time>${t}</time><span>${esc(m)}</span></li>`).join('')}</ol>`;
const serversHTML = d => d.servers.length ? `<div class="servers"><h3>Articles by server</h3>${d.servers.map(([n, p, c, pc]) => `<div class="srv"><span class="n">${n}<small>${p}</small></span><span class="meter" role="img" aria-label="${pc} percent"><i style="width:${pc}%"></i></span><span class="num">${c.toLocaleString('en')}</span></div>`).join('')}
  <p class="par">${d.missing} ${d.par}</p></div>` : '';
function jobDetail(j) {
  const d = DETAIL[j.id] || DETAIL.cosmos;
  const paused = j.state === 'paused';
  return `<button class="btn sm out back" type="button" data-back>${I.back}Back to queue</button>
  <div class="dhead"><div class="t"><h2 id="detail-h" tabindex="-1">${esc(j.title)}</h2><p>${wrap(j.n)} · ${gb(j.size)} · ${j.cat}</p></div>
    <div class="dacts"><button class="btn sm" type="button" data-jobpause="${j.id}">${paused ? 'Resume' : 'Pause'}</button><button class="btn sm" type="button">Move to top</button><button class="btn sm out" type="button" data-delete>Delete…</button></div></div>
  <div data-confirm hidden class="confirm" style="margin-top:12px"><span>Delete this job from the queue?</span><label class="check" style="min-height:30px"><input type="checkbox"> Also delete downloaded files</label><button class="btn sm" type="button" data-confirm-yes>Delete job</button><button class="link" type="button" data-confirm-no>Cancel</button></div>
  ${j.reason ? `<div class="notice" style="margin-top:16px">${st('paused', 'Paused by Downstream')}<span>${esc(j.reason)} Put the folder back, then resume.</span><span class="act"><button class="btn sm" type="button" data-jobpause="${j.id}">Resume job</button></span></div>` : ''}
  ${routeHTML(d.stage, d.stageNote, d.took, { running: running(j), pct: j.state === 'queued' ? 0 : j.pct })}
  <dl class="facts">${d.facts.map(([a, b]) => `<div><dt>${a}</dt><dd>${b}</dd></div>`).join('')}</dl>
  ${serversHTML(d)}
  <div class="tabs" role="tablist" aria-label="Job detail"><button role="tab" type="button" aria-selected="true" data-tab="files">Files · ${d.files.length}</button><button role="tab" type="button" aria-selected="false" data-tab="log">Log</button></div>
  <div data-pane="files">${filesHTML(d)}</div><div data-pane="log" hidden>${logHTML(d)}</div>`;
}

/* ---------- Search ---------- */
const KEYS = { res: 'res', source: 'src', codec: 'codec', cat: 'cat', indexer: 'idx' };
const norm = s => s.toLowerCase().replace(/[._-]/g, ' ');
function parse(q) {
  const out = { words: [], neg: [], ops: {}, size: [], bad: [] };
  q.trim().split(/\s+/).filter(Boolean).forEach(tok => {
    const m = tok.match(/^([a-z]+):(.*)$/i);
    if (tok.startsWith('-') && tok.length > 1) out.neg.push(tok.slice(1).toLowerCase());
    else if (m && m[1].toLowerCase() === 'size') {
      const s = m[2].match(/^([<>])(\d+(?:\.\d+)?)(gb|mb)$/i);
      if (s) out.size.push([s[1], +s[2] / (s[3].toLowerCase() === 'mb' ? 1000 : 1)]);
      else { out.bad.push(tok); out.words.push(m[2].toLowerCase()); }
    } else if (m && KEYS[m[1].toLowerCase()]) out.ops[m[1].toLowerCase()] = m[2].toLowerCase().split(',').filter(Boolean);
    else out.words.push(tok.toLowerCase());
  });
  return out;
}
const SQ = { quill: STATE === 'all' ? 'done' : STATE === 'failed' ? 'failed' : STATE === 'searching' ? 'searching' : 'timeout', sort: 'newest', query: '' };
const val = (r, key) => key === 'idx' ? r.idx.map(x => x.toLowerCase()) : [String(r[key]).toLowerCase()];
function matches(r, p, skip) {
  const nm = norm(r.n);
  if (!p.words.every(w => nm.includes(norm(w)))) return false;
  if (p.neg.some(w => nm.includes(norm(w)))) return false;
  if (p.size.some(([op, v]) => op === '<' ? !(r.size < v) : !(r.size > v))) return false;
  for (const [k, vals] of Object.entries(p.ops)) {
    if (k === skip) continue;
    const have = val(r, KEYS[k]);
    if (!vals.some(v => have.includes(v))) return false;
  }
  return true;
}
const available = () => SQ.quill === 'failed' ? [] : RESULTS;
function setOp(q, key, vals) {
  const toks = q.trim().split(/\s+/).filter(Boolean);
  const i = toks.findIndex(t => t.toLowerCase().startsWith(key + ':'));
  const tok = vals.length ? `${key}:${vals.join(',')}` : null;
  if (i >= 0) { if (tok) toks[i] = tok; else toks.splice(i, 1); } else if (tok) toks.push(tok);
  return toks.join(' ');
}
function setSize(q, min, max) {
  let toks = q.trim().split(/\s+/).filter(t => t && !/^size:/i.test(t));
  if (min) toks.push(`size:>${min}GB`);
  if (max) toks.push(`size:<${max}GB`);
  return toks.join(' ');
}
function mirror(q) {
  const bad = parse(q).bad;
  return q.split(/(\s+)/).map(t => {
    if (/^\s+$/.test(t)) return t;
    const e = esc(t);
    if (bad.includes(t)) return `<span class="bad">${e}</span>`;
    if (t.startsWith('-') && t.length > 1) return `<span class="k">-</span>${esc(t.slice(1))}`;
    const m = t.match(/^([a-z]+:)(.*)$/i);
    return m ? `<span class="k">${esc(m[1])}</span>${esc(m[2])}` : e;
  }).join('');
}
function facetGroup(title, key, values, p, all) {
  const chosen = p.ops[key] || [];
  const base = all.filter(r => matches(r, p, key));
  const rows = values.map(v => {
    const lv = v.toLowerCase();
    const excluded = p.neg.includes(lv);
    const c = base.filter(r => val(r, KEYS[key]).includes(lv)).length;
    if (excluded) return `<label class="o off"><input type="checkbox" disabled>${v}<span>excluded by query</span></label>`;
    if (key === 'cat') return `<label class="o"><input type="radio" name="cat" data-facet="cat" value="${lv}"${chosen.includes(lv) ? ' checked' : ''}>${v}<span>${c}</span></label>`;
    if (key === 'indexer' && v === 'Quill' && SQ.quill !== 'done') return SQ.quill === 'searching' ? `<div class="o">${st('run', 'Quill')}<span>still searching</span></div>` : `<div class="o">${st('fail', 'Quill')}<em>${SQ.quill === 'failed' ? 'failed' : 'timed out'}</em></div>`;
    const on = key === 'indexer' ? (!chosen.length || chosen.includes(lv)) : chosen.includes(lv);
    return `<label class="o${c ? '' : ' off'}"><input type="checkbox" data-facet="${key}" value="${lv}"${on ? ' checked' : ''}${c || on ? '' : ' disabled'}>${v}<span>${c}</span></label>`;
  }).join('');
  const allCount = all.filter(r => matches(r, p, 'cat')).length;
  const allRow = key === 'cat' ? `<label class="o"><input type="radio" name="cat" data-facet="cat" value=""${chosen.length ? '' : ' checked'}>All<span>${allCount}</span></label>` : '';
  return `<fieldset><legend>${title}</legend>${allRow}${rows}</fieldset>`;
}
function filtersHTML(p) {
  const all = available();
  const uniq = k => [...new Set(RESULTS.map(r => r[k]).filter(Boolean))];
  const sz = p.size.reduce((a, [op, v]) => (a[op] = v, a), {});
  return `<div class="sheethd" hidden><h2 class="h">Filters</h2><button class="btn sm" type="button" data-fclose>Show results</button></div>
  <div class="hd"><h2>Filters</h2><button class="link" type="button" data-clear>Clear filters</button></div>
  ${facetGroup('Category', 'cat', ['Movies', 'TV', 'Audio', 'Other'], p, all)}
  ${facetGroup('Resolution', 'res', uniq('res'), p, all)}
  ${facetGroup('Source', 'source', uniq('src'), p, all)}
  ${facetGroup('Codec', 'codec', ['x264', 'AVC', 'HEVC'], p, all)}
  <fieldset><legend>Size</legend><div class="range"><input class="input" inputmode="decimal" aria-label="Minimum size in GB" placeholder="Min GB" data-size="min" value="${sz['>'] ?? ''}"><span>to</span><input class="input" inputmode="decimal" aria-label="Maximum size in GB" placeholder="Max GB" data-size="max" value="${sz['<'] ?? ''}"></div></fieldset>
  ${facetGroup('Indexer', 'indexer', INDEXERS, p, all)}`;
}
const ageText = d => d >= 365 ? `${(d / 365).toFixed(1)} y` : `${d} d`;
function resultRow(r) {
  const state = r.st === 'run' ? st('run', 'Downloading') : r.st === 'done' ? st('done', 'Downloaded') : r.st === 'queued' ? st('idle', 'Queued')
    : `<button class="btn pri sm grab" type="button" data-grab="${r.id}" aria-label="Grab ${esc(r.n)}">Grab</button>`;
  const srcs = `${r.idx.length} indexer${r.idx.length > 1 ? 's' : ''}`;
  return `<div class="r" data-res="${r.id}"><span class="n"><span class="nm">${wrap(r.n)}</span><small>${r.tags}</small><span class="rf">${gb(r.size)} · ${ageText(r.age)} · ${srcs}</span></span><span class="num">${gb(r.size)}</span><span class="num">${ageText(r.age)}</span><span class="src">${srcs}</span><span class="cell">${state}</span></div>`;
}
function renderSearch(opts = {}) {
  const main = $('#main');
  const q = SQ.query;
  const p = parse(q);
  const all = available();
  const list = all.filter(r => matches(r, p));
  const sorters = { newest: (a, b) => a.age - b.age, relevance: (a, b) => a.rank - b.rank, size: (a, b) => b.size - a.size, grabs: (a, b) => b.grabs - a.grabs };
  list.sort(sorters[SQ.sort]);
  const answered = SQ.quill === 'done' ? 4 : 3;
  const hidden = p.neg.map(w => [w, all.filter(r => matches(r, { ...p, neg: p.neg.filter(x => x !== w) }) && norm(r.n).includes(w)).length]).filter(([, c]) => c);
  const merged = list.reduce((s, r) => s + r.idx.length - 1, 0);
  const activeOps = q.trim().split(/\s+/).filter(t => t.includes(':') || (t.startsWith('-') && t.length > 1));
  const failedNotice = SQ.quill === 'timeout' ? `<div class="notice">${st('fail', 'Quill timed out after 15 s')}<span>Results from the other 3 indexers are shown.</span><span class="act"><button class="btn sm" type="button" data-retry>Retry Quill</button></span></div>`
    : SQ.quill === 'searching' ? `<div class="notice">${st('run', 'Quill is still searching')}<span>Its results join below when it answers.</span></div>` : '';
  const expired = STATE === 'expired' ? `<div class="notice">${st('wait', 'This search has expired')}<span>Downstream keeps a search for 15 minutes. What you see below is from before.</span><span class="act"><button class="btn sm" type="button" data-rerun>Run it again</button></span></div>` : '';
  const problems = p.bad.length ? `<div class="notice">${st('wait', 'Part of the query was searched as plain text')}<span>${p.bad.map(b => `${esc(b)}: size needs a number with a unit, like 2GB.`).join(' ')}</span></div>` : '';
  let body;
  if (!q) {
    body = `<p class="mute" style="font-size:13.5px">Try <b>res:1080p</b>, <b>-hevc</b>, <b>size:&lt;8GB</b> or <b>s02e03</b>. <button class="link" type="button" data-syntax>All operators</button></p>
      <div class="cols2"><section><h2 class="h" style="margin-bottom:8px">Recent searches</h2><ul class="list">${['sintel res:2160p -hevc', 'tears of steel', 'big buck bunny res:1080p', 'debian 12 dvd', 'cosmos laundromat size:<30GB'].map(s => `<li><button class="q-recent" type="button" data-q="${esc(s)}">${esc(s)}</button></li>`).join('')}</ul></section>
      <section><h2 class="h" style="margin-bottom:8px">Saved searches</h2><ul class="list">${['blender res:2160p', 'fedora workstation'].map(s => `<li><button class="q-recent" type="button" data-q="${esc(s)}">${esc(s)}</button></li>`).join('')}</ul><p class="mute" style="font-size:13.5px;margin-top:12px">Saving a search from here comes later.</p></section></div>`;
  } else if (SQ.quill === 'failed') {
    body = `<div class="empty"><h2>No indexer could answer</h2><p>Downstream asked all four. None of them returned results.</p>
      <ul class="list" style="margin-bottom:16px">${[['Northwind', 'rejected the API key. Check the key in Settings.'], ['Harbor', 'timed out after 15 s.'], ['Lumen', 'answered HTTP 503 Service Unavailable.'], ['Quill', 'timed out after 15 s.']].map(([n, e]) => `<li>${st('fail', n)}<span>${e}</span></li>`).join('')}</ul>
      <div class="chips"><button class="btn" type="button" data-rerun>Retry all</button><a class="btn out" href="${href('settings.html')}#indexers">Indexer settings</a></div></div>`;
  } else if (!list.length) {
    body = `<div class="empty"><h2>No results for ${esc(q)}</h2><p>${activeOps.length ? 'These parts of the query narrow it down. Remove one to widen the search.' : 'No indexer has a release with these words.'}</p>
      <div class="chips">${activeOps.map(t => `<button class="chip" type="button" data-drop="${esc(t)}">Remove ${esc(t)}${I.close}</button>`).join('')}</div></div>`;
  } else {
    body = `<div class="${STATE === 'expired' ? 'stale' : ''}"><div class="th" aria-hidden="true"><span>Release</span><span class="num">Size</span><span class="num">Age</span><span>Sources</span><span>State</span></div>
      ${list.map(resultRow).join('')}<p class="foot">All ${list.length} shown</p></div>`;
  }
  const meta = q && SQ.quill !== 'failed' ? `<div class="meta"><span class="facts-line"><b>${list.length} of ${all.length} results</b> · ${merged} duplicates merged${hidden.map(([w, c]) => ` · ${c} hidden by -${esc(w)}`).join('')} · ${answered} of 4 indexers answered</span>
      <button class="btn sm filters-btn" type="button" data-fopen>Filters${activeOps.length ? ` · ${activeOps.length}` : ''}</button>
      <label class="sort">Sort<span class="selectwrap"><select class="select" data-sort>${[['newest', 'Newest first'], ['relevance', 'Best match'], ['size', 'Largest first'], ['grabs', 'Most grabbed']].map(([v, w]) => `<option value="${v}"${SQ.sort === v ? ' selected' : ''}>${w}</option>`).join('')}</select>${I.down}</span></label></div>` : '';
  const side = q ? filtersHTML(p) : `<div class="hd"><h2>Indexers</h2></div><fieldset><legend>Ready to search</legend>${INDEXERS.map(n => `<div class="o">${n === 'Quill' && SQ.quill !== 'done' ? st('wait', n) + '<span>slow today</span>' : st('done', n) + '<span>ready</span>'}</div>`).join('')}</fieldset>`;
  if (!opts.keepQuery) {
    main.innerHTML = `<h1 class="sr">Search (synthetic demo data)</h1><aside class="side" id="filters" aria-label="Filters"></aside>
    <section class="main"><form class="q" role="search" data-qform>${I.search.replace('width="16" height="16"', 'width="24" height="24" class="qi"')}
      <span class="qfield"><span class="qmirror" aria-hidden="true"></span><input id="query" name="q" aria-label="Search all indexers" placeholder="Search all indexers" autocomplete="off" spellcheck="false"></span>
      <button class="btn synbtn" type="button" data-syntax aria-expanded="false" aria-controls="syntax">Syntax</button></form>
      <dl class="syntax" id="syntax" hidden>${[['res:1080p', 'Resolution: 720p, 1080p, 2160p'], ['-hevc', 'Leave out releases with this word'], ['size:<8GB', 'Smaller (or > larger) than a size'], ['source:bluray', 'Source: bluray, web-dl, remux, webrip'], ['codec:x264', 'Codec: x264, avc, hevc'], ['s02e03', 'Season and episode'], ['cat:tv', 'Category: movies, tv, audio, other'], ['indexer:harbor', 'Ask only these indexers'], ['"exact words"', 'Words in this order']].map(([a, b]) => `<div><dt>${a}</dt><dd>${b}</dd></div>`).join('')}</dl>
      <div data-results></div></section>`;
    const inp = $('#query'); inp.value = q; $('.qmirror').innerHTML = mirror(q);
  }
  $('#filters').innerHTML = side;
  $('[data-results]').innerHTML = `${expired}${problems}${q ? failedNotice : ''}${meta}${body}`;
}
function runQuery(q, keepQuery) {
  SQ.query = q.trim();
  const inp = $('#query');
  if (inp && inp.value !== SQ.query && !keepQuery) inp.value = SQ.query;
  if (inp) { $('.qmirror').innerHTML = mirror(inp.value); }
  const url = new URL(location.href);
  if (SQ.query) url.searchParams.set('q', SQ.query); else url.searchParams.delete('q');
  history.replaceState(null, '', url);
  renderSearch({ keepQuery: true });
}
function initSearch() {
  SQ.query = P.get('q') ?? (STATE === 'idle' ? '' : STATE === 'empty' ? 'sintel res:2160p -hevc size:<1GB' : STATE === 'querror' ? 'sintel size:big -hevc' : 'sintel res:2160p -hevc');
  renderSearch();
  const main = $('#main');
  const inp = $('#query');
  inp.addEventListener('input', () => { $('.qmirror').innerHTML = mirror(inp.value); });
  inp.addEventListener('scroll', () => { $('.qmirror').scrollLeft = inp.scrollLeft; });
  if (!SQ.query) inp.focus();
  main.addEventListener('submit', e => { if (e.target.matches('[data-qform]')) { e.preventDefault(); runQuery(inp.value, true); } });
  main.addEventListener('change', e => {
    const t = e.target;
    if (t.dataset.facet) {
      const key = t.dataset.facet;
      let vals;
      if (key === 'cat') vals = t.value ? [t.value] : [];
      else vals = $$(`[data-facet="${key}"]:checked`).map(x => x.value);
      if (key === 'indexer' && vals.length === $$('[data-facet="indexer"]').length) vals = [];
      runQuery(setOp(inp.value, key, vals));
      const again = $(`[data-facet="${key}"][value="${t.value}"]`); if (again && !phone()) again.focus();
    } else if (t.dataset.size) {
      const n = v => (v.match(/\d+(\.\d+)?/) || [''])[0];
      runQuery(setSize(inp.value, n($('[data-size=min]').value), n($('[data-size=max]').value)));
    } else if (t.dataset.sort) { SQ.sort = t.value; renderSearch({ keepQuery: true }); $('[data-sort]').focus(); }
  });
  main.addEventListener('click', e => {
    const b = e.target.closest('button'); if (!b) return;
    if (b.dataset.grab) grab(b, RESULTS[+b.dataset.grab]);
    else if (b.dataset.drop) runQuery(inp.value.split(/\s+/).filter(t => t !== b.dataset.drop).join(' '));
    else if (b.dataset.q) runQuery(b.dataset.q);
    else if (b.hasAttribute('data-clear')) { const p = parse(inp.value); runQuery([...p.words, ...p.neg.map(w => '-' + w)].join(' ')); }
    else if (b.hasAttribute('data-syntax')) { const s = $('#syntax'); s.hidden = !s.hidden; $$('[data-syntax][aria-expanded]').forEach(x => x.setAttribute('aria-expanded', String(!s.hidden))); }
    else if (b.hasAttribute('data-retry')) { SQ.quill = 'searching'; renderSearch({ keepQuery: true }); setTimeout(() => { SQ.quill = 'done'; RESULTS[1].idx.push('Quill'); RESULTS[4].idx.push('Quill'); renderSearch({ keepQuery: true }); announce('Quill answered with 2 results, both already listed.'); }, 1400); }
    else if (b.hasAttribute('data-rerun')) { if (SQ.quill === 'failed') SQ.quill = 'done'; const u = new URL(location.href); u.searchParams.delete('state'); history.replaceState(null, '', u); location.reload(); }
    else if (b.hasAttribute('data-fopen')) openFilters();
    else if (b.hasAttribute('data-fclose')) closeFilters();
  });
}
/* phone: the filter column becomes a sheet from the bottom edge */
let fReturn = null;
function openFilters() {
  fReturn = document.activeElement;
  const s = $('#filters'); s.classList.add('as-sheet'); s.setAttribute('role', 'dialog'); s.setAttribute('aria-modal', 'true');
  const scrim = document.createElement('div'); scrim.className = 'fscrim'; scrim.addEventListener('click', closeFilters); document.body.append(scrim);
  $('[data-fclose]', s).focus();
}
function closeFilters() {
  const s = $('#filters'); if (!s || !s.classList.contains('as-sheet')) return;
  s.classList.remove('as-sheet'); s.removeAttribute('role'); s.removeAttribute('aria-modal');
  $$('.fscrim').forEach(x => x.remove());
  const b = $('[data-fopen]') || fReturn; if (b) b.focus();
}

/* ---------- authored motion 1: a grabbed release travels into the run bar ---------- */
const flights = new Set();
function grab(btn, r) {
  if (btn.getAttribute('aria-busy') === 'true') return;
  btn.setAttribute('aria-busy', 'true'); btn.textContent = 'Grabbing';
  setTimeout(() => {
    const row = btn.closest('.r'); if (!row) return;
    const name = $('.nm', row);
    r.st = 'queued'; saveGrab(r);
    JOBS.push(J({ id: 'g' + JOBS.length, title: r.n, n: r.n, cat: r.cat, state: 'queued', size: r.size, left: r.size }));
    const land = () => {
      const cell = $('.cell', row); if (cell) cell.innerHTML = st('idle', 'Queued');
      renderRunbar(true);
      announce(`Queued ${r.n} in ${r.cat}.`);
    };
    const target = $(phone() ? '#runbar .now' : '#runbar .sum');
    if (reduced() || !name || !target) { land(); return; }
    const a = name.getBoundingClientRect(), b = target.getBoundingClientRect();
    const ghost = document.createElement('div');
    ghost.className = 'ghost'; ghost.setAttribute('aria-hidden', 'true'); ghost.textContent = r.n;
    ghost.style.left = a.left + 'px'; ghost.style.top = a.top + 'px';
    document.body.append(ghost);
    const w = ghost.getBoundingClientRect().width;
    const s = Math.max(.45, Math.min(1, b.width / w));
    const dx = b.left - a.left, dy = b.top + b.height / 2 - 10 - a.top;
    /* the name lifts a little, then curves down into the run bar: x leads, y follows */
    const anim = ghost.animate([
      { transform: 'translate(0,0) scale(1)', opacity: 1 },
      { transform: `translate(${dx * .45}px,${dy * .22 - 18}px) scale(${(1 + s) / 2})`, opacity: 1, offset: .45 },
      { transform: `translate(${dx * .94}px,${dy * .96}px) scale(${s})`, opacity: 1, offset: .86 },
      { transform: `translate(${dx}px,${dy}px) scale(${s * .9})`, opacity: 0 },
    ], { duration: 760, easing: 'cubic-bezier(.33,.6,.25,1)' });
    const cell = $('.cell', row); if (cell) cell.innerHTML = '<span class="st idle" style="opacity:.6">Queued</span>';
    flights.add(anim);
    anim.onfinish = anim.oncancel = () => { ghost.remove(); flights.delete(anim); land(); };
  }, 420);
}

/* ---------- Queue page ---------- */
function initQueue(keepDetail) {
  const main = $('#main');
  const sel = P.get('job') || (JOBS[1] ? JOBS[1].id : null);
  const t = totals();
  const banner = QUEUE.paused ? `<div class="notice">${st('paused', 'All downloads are paused')}<span>Jobs keep their place. Post-processing goes on.</span><span class="act"><button class="btn sm" type="button" data-pause>Resume</button></span></div>`
    : STATE === 'engine' ? `<div class="notice">${st('paused', 'Elephants Dream was paused')}<span>Its folder was removed from the disk.</span><span class="act"><button class="btn sm" type="button" data-jobpause="ed">Resume job</button></span></div>` : '';
  if (!JOBS.length) {
    main.className = 'page';
    main.innerHTML = `<h1 class="sr">Queue (synthetic demo data)</h1><aside class="side" aria-label="Queue"><div class="hd"><h2>Queue</h2></div><p class="mute" style="font-size:13.5px">Nothing to download.</p></aside>
      <section class="main"><div class="dropzone"><div><h2>Drop NZB files here, paste a link, or search for something</h2><p style="margin-top:6px">New jobs start right away.</p></div><div class="chips"><button class="btn" type="button" data-add>Add NZB</button><a class="btn out" href="${href('index.html')}">Go to Search</a></div></div></section>`;
    return;
  }
  main.className = 'qpage' + ((keepDetail ?? (P.get('job') && innerWidth < 1100)) ? ' show-detail' : '');
  main.innerHTML = `<h1 class="sr">Queue (synthetic demo data)</h1>
    <section class="qlist" aria-label="Jobs"><div class="hd"><h2>Queue</h2><span class="mute">${t.active} active · ${t.waiting} waiting · ${gb(t.left)} left</span></div>${banner}<div data-jobs>${JOBS.map((j, i) => jobRow(j, i)).join('')}</div></section>
    <section class="detail" aria-labelledby="detail-h" data-detail></section>`;
  const show = (id, focus) => {
    const j = JOBS.find(x => x.id === id) || JOBS[0];
    $$('.job', main).forEach(r => r.classList.toggle('sel', r.dataset.row === j.id));
    $$('.job .open', main).forEach(a => a.toggleAttribute('aria-current', a.dataset.job === j.id));
    $('[data-detail]').innerHTML = jobDetail(j);
    if (focus) $('#detail-h').focus({ preventScroll: !phone() });
  };
  show(sel);
  main.addEventListener('click', e => {
    const a = e.target.closest('[data-job]');
    if (a) { e.preventDefault(); show(a.dataset.job, true); main.classList.add('show-detail'); const u = new URL(location.href); u.searchParams.set('job', a.dataset.job); history.replaceState(null, '', u); if (phone()) scrollTo(0, 0); return; }
    const b = e.target.closest('button'); if (!b) return;
    if (b.hasAttribute('data-back')) { main.classList.remove('show-detail'); const r = $(`.job[data-row] .open[aria-current]`); if (r) r.focus(); }
    else if (b.hasAttribute('data-delete')) { $('[data-confirm]').hidden = false; $('[data-confirm-no]').focus(); }
    else if (b.hasAttribute('data-confirm-no')) { $('[data-confirm]').hidden = true; $('[data-delete]').focus(); }
    else if (b.dataset.tab) { $$('[data-tab]').forEach(x => x.setAttribute('aria-selected', String(x === b))); $$('[data-pane]').forEach(p => { p.hidden = p.dataset.pane !== b.dataset.tab; }); }
  });
}

/* ---------- History page ---------- */
function historyDetail(h) {
  const facts = h.ok ? [['Final path', `${esc(h.path)}`], ['Size', gb(h.size)], ['Took', h.took], ['Average speed', h.speed]] : [['Failed at', STAGES[h.failedAt]], ['Size', gb(h.size)], ['Ran for', h.took], ['Category', h.cat]];
  return `${routeHTML(h.ok ? 7 : h.failedAt, '', h.stages, { failedAt: h.ok ? undefined : h.failedAt, done: h.ok })}
  ${h.ok ? '' : `<div class="reason">${st('fail', esc(h.reason.split(':')[0]))}<p>${esc(h.reason.split(': ').slice(1).join(': '))} ${esc(h.did)}</p>
    ${h.retry.length ? `<div class="acts">${h.retry.map(r => `<button class="btn" type="button" data-retryjob="${h.id}">${r}</button>`).join('')}<button class="btn out" type="button" data-hdelete>Delete entry…</button></div>` : `<p class="mute" style="margin-top:10px;font-size:13.5px">${esc(h.hint)}</p><div class="acts"><a class="btn" href="${href('index.html')}?q=${encodeURIComponent(h.title.toLowerCase())}">Search again</a><button class="btn out" type="button" data-hdelete>Delete entry…</button></div>`}
    <details class="raw"><summary>Tool output</summary><pre>${esc(h.raw)}</pre></details></div>`}
  <dl class="facts">${facts.map(([a, b]) => `<div><dt>${a}</dt><dd style="overflow-wrap:anywhere">${b}</dd></div>`).join('')}</dl>
  ${h.ok ? `<div class="chips"><button class="btn sm" type="button" data-copy="${esc(h.path)}">Copy path</button><button class="btn sm out" type="button" data-hdelete>Delete entry…</button></div>` : ''}
  <div data-hconfirm hidden class="confirm" style="margin-top:12px"><span>Delete this entry?</span><label class="check" style="min-height:30px"><input type="checkbox"> Also delete its files</label><button class="btn sm" type="button">Delete entry</button><button class="link" type="button" data-hcancel>Cancel</button></div>`;
}
function initHistory() {
  const main = $('#main');
  const F = { status: 'all', cat: 'all', text: '', open: STATE === 'none' ? null : 'spring' };
  const failed = HISTORY.filter(h => !h.ok).length;
  const draw = () => {
    const list = HISTORY.filter(h => (F.status === 'all' || (F.status === 'failed') !== h.ok) && (F.cat === 'all' || h.cat === F.cat) && (!F.text || norm(h.n).includes(norm(F.text))));
    const count = (s, c) => HISTORY.filter(h => (s === 'all' || (s === 'failed') !== h.ok) && (c === 'all' || h.cat === c)).length;
    $('#hside').innerHTML = `<div class="hd"><h2>Filters</h2></div>
      <fieldset><legend>Status</legend>${[['all', 'All'], ['completed', 'Completed'], ['failed', 'Failed']].map(([v, w]) => `<label class="o"><input type="radio" name="hs" data-hs="${v}"${F.status === v ? ' checked' : ''}>${w}<span>${count(v, F.cat)}</span></label>`).join('')}</fieldset>
      <fieldset><legend>Category</legend>${['all', 'Movies', 'Software'].map(v => `<label class="o"><input type="radio" name="hc" data-hc="${v}"${F.cat === v ? ' checked' : ''}>${v === 'all' ? 'All' : v}<span>${count(F.status, v)}</span></label>`).join('')}</fieldset>
      <fieldset><legend><label for="htext">Name contains</label></legend><input class="input" id="htext" value="${esc(F.text)}" placeholder="Filter by name" autocomplete="off"></fieldset>`;
    $('[data-hlist]').innerHTML = list.length ? `<div class="th hrow" aria-hidden="true"><span>Release</span><span>Category</span><span class="num">Size</span><span>Finished</span><span>State</span></div>
      ${list.map(h => `<div class="r hrow${F.open === h.id ? ' sel' : ''}"><span class="n"><button class="rowbtn" type="button" data-hopen="${h.id}" aria-expanded="${F.open === h.id}">${wrap(h.n)}</button><span class="rf">${h.cat} · ${gb(h.size)} · ${h.when}</span></span><span class="src">${h.cat}</span><span class="num">${gb(h.size)}</span><span class="src">${h.when}<small style="display:block;font-size:12.5px">took ${h.took}</small></span><span>${h.ok ? st('done', 'Completed') : st('fail', 'Failed')}</span></div>
        ${F.open === h.id ? `<div class="hx" role="region" aria-label="Details for ${esc(h.title)}">${historyDetail(h)}</div>` : ''}`).join('')}
      <p class="foot">${list.length} of ${HISTORY.length} entries</p>`
      : `<div class="empty"><h2>No entries match</h2><p>Finished downloads show up here.</p><button class="btn" type="button" data-hreset>Show all entries</button></div>`;
    $('[data-hchips]').innerHTML = [['all', 'All'], ['completed', 'Completed'], ['failed', `Failed (${failed})`]].map(([v, w]) => `<button class="chip" type="button" data-hs="${v}" aria-pressed="${F.status === v}">${w}</button>`).join('');
  };
  main.innerHTML = `<h1 class="sr">History (synthetic demo data)</h1><aside class="side" id="hside" aria-label="Filters"></aside>
    <section class="main"><div class="hd" style="margin-bottom:8px"><h2>History</h2><span class="mute" style="font-size:13.5px">${HISTORY.length} entries · newest first</span></div>
    <div class="hfilters chips" data-hchips style="margin-bottom:12px"></div><div data-hlist></div></section>`;
  if (STATE === 'empty') { main.querySelector('.main').innerHTML = `<div class="empty"><h2>Finished downloads show up here</h2><p>Nothing has finished yet.</p><a class="btn" href="${href('index.html')}">Go to Search</a></div>`; $('#hside').innerHTML = '<div class="hd"><h2>Filters</h2></div><p class="mute" style="font-size:13.5px">Nothing to filter yet.</p>'; return; }
  draw();
  main.addEventListener('change', e => {
    const t = e.target;
    if (t.dataset.hs) { F.status = t.dataset.hs; draw(); $(`[data-hs="${F.status}"]`, $('#hside')).focus(); }
    if (t.dataset.hc) { F.cat = t.dataset.hc; draw(); $(`[data-hc="${F.cat}"]`).focus(); }
  });
  main.addEventListener('input', e => { if (e.target.id === 'htext') { F.text = e.target.value; const pos = e.target.selectionStart; draw(); const i = $('#htext'); i.focus(); i.setSelectionRange(pos, pos); } });
  main.addEventListener('click', e => {
    const b = e.target.closest('button'); if (!b) return;
    if (b.dataset.hopen) { F.open = F.open === b.dataset.hopen ? null : b.dataset.hopen; draw(); $(`[data-hopen="${b.dataset.hopen}"]`).focus(); }
    else if (b.dataset.hs && b.classList.contains('chip')) { F.status = b.dataset.hs; draw(); $(`.chip[data-hs="${F.status}"]`).focus(); }
    else if (b.hasAttribute('data-hreset')) { Object.assign(F, { status: 'all', cat: 'all', text: '' }); draw(); }
    else if (b.hasAttribute('data-hdelete')) { const c = $('[data-hconfirm]', b.closest('.hx')); c.hidden = false; $('[data-hcancel]', c).focus(); }
    else if (b.hasAttribute('data-hcancel')) { b.closest('[data-hconfirm]').hidden = true; }
    else if (b.dataset.copy) { navigator.clipboard?.writeText(b.dataset.copy).catch(() => {}); b.textContent = 'Copied'; announce('Path copied.'); setTimeout(() => { b.textContent = 'Copy path'; }, 1600); }
    else if (b.dataset.retryjob) { b.setAttribute('aria-busy', 'true'); b.textContent = 'Back in the queue'; announce('The job is back in the queue.'); }
  });
}

/* ---------- Settings page ---------- */
function initSettings() {
  const main = $('#main');
  const sections = $$('[data-section]');
  const pick = () => {
    const id = location.hash.slice(1);
    const has = sections.some(s => s.id === id);
    document.body.classList.toggle('has-section', has);
    const cur = has ? id : 'servers';
    sections.forEach(s => { s.hidden = s.id !== cur; });
    $$('.snav a').forEach(a => a.setAttribute('aria-current', String(a.hash === '#' + cur)));
  };
  pick(); addEventListener('hashchange', () => { pick(); const h = $(`#${location.hash.slice(1)} h2`); if (h) { h.tabIndex = -1; h.focus(); } });
  const bar = $('[data-savebar]'); const form = $('[data-editor]');
  if (form) {
    const initial = new Map($$('input', form).map(i => [i, i.type === 'checkbox' ? i.checked : i.value]));
    const dirty = () => [...initial].some(([i, v]) => (i.type === 'checkbox' ? i.checked : i.value) !== v);
    form.addEventListener('input', () => { bar.dataset.dirty = String(dirty() || bar.dataset.start === 'dirty'); bar.hidden = bar.dataset.dirty !== 'true'; });
    $('[data-discard]')?.addEventListener('click', () => { initial.forEach((v, i) => { if (i.type === 'checkbox') i.checked = v; else i.value = i.dataset.orig ?? v; }); bar.dataset.start = ''; bar.hidden = true; $$('[data-conerr]').forEach(x => { x.hidden = true; }); announce('Changes discarded.'); });
    $('[data-save]')?.addEventListener('click', e => { const b = e.currentTarget; b.setAttribute('aria-busy', 'true'); b.textContent = 'Saving'; setTimeout(() => { bar.innerHTML = `${st('done', 'Saved')}`; announce('Server saved.'); }, 700); });
  }
  if (STATE === 'toomany') {
    $$('[data-conerr]').forEach(x => { x.hidden = false; });
    $('#s-conn').setAttribute('aria-invalid', 'true');
    $('[data-testres]').innerHTML = `${st('fail', 'Too many connections')}<span>Skerry News allows 20 on this account. Set Connections to 20 or fewer.</span>`;
  }
  main.addEventListener('click', e => {
    const b = e.target.closest('button'); if (!b) return;
    if (b.hasAttribute('data-test')) { const out = $('[data-testres]'); out.innerHTML = st('run', 'Testing the connection…'); b.disabled = true; setTimeout(() => { b.disabled = false; out.innerHTML = STATE === 'toomany' ? `${st('fail', 'Too many connections')}<span>Skerry News allows 20 on this account. Set Connections to 20 or fewer.</span>` : `${st('done', 'Works')}<span>Logged in and opened 30 connections in 1.2 s.</span>`; }, 900); }
  });
}

/* ---------- Onboarding and login ---------- */
function initOnboarding() {
  const steps = ['welcome', 'server', 'indexer', 'done'];
  const go = (s, first) => {
    $$('[data-step]').forEach(x => { x.hidden = x.dataset.step !== s; });
    const i = steps.indexOf(s);
    $$('.steps li').forEach((li, k) => {
      li.toggleAttribute('aria-current', k === i); if (k === i) li.setAttribute('aria-current', 'step');
      $('.st', li).className = `st ${k < i ? 'done' : k === i ? 'run' : 'idle'}`;
    });
    const h = $(`[data-step="${s}"] h1`); if (h && !first) { h.tabIndex = -1; h.focus(); }
    const u = new URL(location.href); u.searchParams.set('step', s); history.replaceState(null, '', u);
  };
  go(steps.includes(P.get('step')) ? P.get('step') : 'welcome', true);
  document.addEventListener('click', e => {
    const b = e.target.closest('[data-go]'); if (!b) return;
    e.preventDefault(); go(b.dataset.go);
  });
  document.addEventListener('click', e => {
    const b = e.target.closest('[data-otest]'); if (!b) return;
    const out = $(`[data-ores="${b.dataset.otest}"]`); out.innerHTML = st('run', 'Testing…');
    setTimeout(() => { out.innerHTML = b.dataset.otest === 'server' ? `${st('done', 'Works')}<span>Logged in and opened 20 connections.</span>` : `${st('done', 'Works')}<span>Supports TV and movie search, 42 categories.</span>`; }, 900);
  });
  const url = $('#ixurl');
  url?.addEventListener('input', () => {
    const m = url.value.match(/[?&]apikey=([^&]+)/i);
    if (m) { $('#ixkey').value = m[1]; url.value = url.value.replace(/[?&]apikey=[^&]+/i, ''); $('[data-split]').hidden = false; }
  });
}
function initLogin() {
  const form = $('[data-login]'), key = $('#apikey'), msg = $('[data-loginmsg]'), btn = $('button[type=submit]', form);
  const show = s => {
    msg.hidden = !s; key.removeAttribute('aria-invalid');
    if (s === 'wrong') { msg.innerHTML = st('fail', "That API key doesn't match."); key.setAttribute('aria-invalid', 'true'); }
    if (s === 'unreachable') msg.innerHTML = st('fail', "Can't reach Downstream.");
  };
  show(['wrong', 'unreachable'].includes(STATE) ? STATE : '');
  if (STATE === 'pending') { btn.setAttribute('aria-busy', 'true'); btn.textContent = 'Logging in'; }
  key.focus();
  form.addEventListener('submit', e => {
    e.preventDefault(); show('');
    btn.setAttribute('aria-busy', 'true'); btn.textContent = 'Logging in';
    setTimeout(() => {
      const v = key.value.trim(); key.value = '';
      btn.removeAttribute('aria-busy'); btn.textContent = 'Log in';
      if (v.toLowerCase() === 'demo') location.href = href('index.html'); else { show('wrong'); key.focus(); }
    }, 700);
  });
}

/* ---------- start page: every screen and state ---------- */
const HUB = [
  ['index.html', 'Search', '', 'Results, one indexer timed out'], ['index.html', 'Search', 'state=all', 'Results, every indexer answered'],
  ['index.html', 'Search', 'state=idle', 'No query yet'], ['index.html', 'Search', 'state=empty', 'No results'],
  ['index.html', 'Search', 'state=querror', 'Part of the query not understood'], ['index.html', 'Search', 'state=expired', 'Search expired'],
  ['index.html', 'Search', 'state=searching', 'One indexer still searching'], ['index.html', 'Search', 'state=failed', 'Every indexer failed'], ['index.html', 'Search', 'state=offline', 'Daemon offline'],
  ['queue.html', 'Queue', '', 'Running, job detail open'], ['queue.html', 'Queue', 'job=sintel', 'Downloading job'],
  ['queue.html', 'Queue', 'state=paused', 'All downloads paused'], ['queue.html', 'Queue', 'state=engine', 'Job paused by Downstream'],
  ['queue.html', 'Queue', 'state=empty', 'Empty queue'], ['queue.html', 'Queue', 'state=loginfail', 'Run bar warning: server login failed'], ['queue.html', 'Queue', 'state=diskfull', 'Run bar error: disk almost full'], ['queue.html', 'Queue', 'state=offline', 'Daemon offline'],
  ['history.html', 'History', '', 'Failed job open'], ['history.html', 'History', 'state=empty', 'Nothing finished yet'],
  ['settings.html', 'Settings', '', 'Server editor, unsaved change'], ['settings.html', 'Settings', 'state=toomany', 'Server test failed'],
  ['settings.html#indexers', 'Settings', '', 'Indexers'], ['settings.html#categories', 'Settings', '', 'Categories'],
  ['settings.html#paths', 'Settings', '', 'Paths'], ['settings.html#downloads', 'Settings', '', 'Downloads and tools'],
  ['onboarding.html', 'First run', 'step=welcome', 'Welcome'], ['onboarding.html', 'First run', 'step=server', 'News server'],
  ['onboarding.html', 'First run', 'step=indexer', 'Indexer'], ['onboarding.html', 'First run', 'step=done', 'Done'],
  ['login.html', 'Log in', '', 'Idle'], ['login.html', 'Log in', 'state=wrong', 'Wrong key'],
  ['login.html', 'Log in', 'state=unreachable', "Can't reach Downstream"], ['login.html', 'Log in', 'state=pending', 'Logging in'],
];
function initStart() {
  const link = (f, q, t) => { const [file, hash] = f.split('#'); return `${file}?${q ? q + '&' : ''}theme=${t}${hash ? '#' + hash : ''}`; };
  $('[data-hub]').innerHTML = HUB.map(([f, s, q, w]) => `<tr><td>${s}</td><td>${w}</td><td><a href="${link(f, q, 'dark')}">Open in Fjord</a></td><td><a href="${link(f, q, 'light')}">Open in Papier</a></td></tr>`).join('');
}

/* ---------- boot ---------- */
document.addEventListener('DOMContentLoaded', () => {
  document.body.append(live);
  if (OFFLINE) document.body.classList.add('is-offline');
  if (!solo) shell();
  if (page === 'search') initSearch();
  if (page === 'queue') initQueue();
  if (page === 'history') initHistory();
  if (page === 'settings') initSettings();
  if (page === 'onboarding') initOnboarding();
  if (page === 'login') initLogin();
  if (page === 'start') initStart();
  if (OFFLINE) $$('#main, #runbar').forEach(m => { m.setAttribute('data-live', ''); m.inert = true; });
  syncTheme();

  document.addEventListener('click', e => {
    const b = e.target.closest('button, [data-close]'); if (!b) return;
    if (b.hasAttribute('data-theme-toggle')) toggleTheme();
    else if (b.dataset.pw) { const i = $('#' + b.dataset.pw); const show = i.type === 'password'; i.type = show ? 'text' : 'password'; b.setAttribute('aria-label', (show ? 'Hide ' : 'Show ') + (b.dataset.pw === 'apikey' || b.dataset.pw === 'ixkey' ? 'API key' : 'password')); }
    else if (b.classList.contains('opener')) document.body.classList.contains('sheet-open') ? closeSheet() : openSheet('queue', b);
    else if (b.hasAttribute('data-add')) openSheet('add', b);
    else if (b.hasAttribute('data-close')) closeSheet();
    else if (b.hasAttribute('data-pause')) {
      QUEUE.paused = !QUEUE.paused; renderRunbar();
      announce(QUEUE.paused ? 'All downloads paused.' : 'Downloads resumed.');
      if (page === 'queue') initQueueRedraw(); $('#runbar [data-pause]').focus();
    } else if (b.dataset.jobpause) {
      const j = JOBS.find(x => x.id === b.dataset.jobpause);
      if (j) {
        if (j.state === 'paused') { j.state = j.pct > 0 ? 'downloading' : 'queued'; j.speed = j.speed || '0 MB/s'; j.eta = j.eta || 'starting'; j.reason = null; }
        else if (j.state !== 'cleaning') { j.prev = j.state; j.state = 'paused'; }
        announce(`${j.title} ${j.state === 'paused' ? 'paused' : 'resumed'}.`);
        renderRunbar();
        if (document.body.classList.contains('sheet-open')) { const mode = $('#sheet [data-addform]') ? 'add' : 'queue'; $('#sheet .in').innerHTML = sheetHTML(mode); }
        if (page === 'queue') initQueueRedraw(j.id);
      }
    }
  });
  document.addEventListener('submit', e => { if (e.target.matches('[data-addform]')) { e.preventDefault(); const b = $('button[type=submit]', e.target); b.textContent = 'Added'; announce('NZB added to the queue.'); } });
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape') {
      flights.forEach(a => a.finish());
      if ($('#filters.as-sheet')) closeFilters(); else closeSheet();
      return;
    }
    const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName);
    if (typing || e.metaKey || e.ctrlKey || e.altKey || solo) return;
    if (e.key === '/') { e.preventDefault(); if (page === 'search') $('#query').focus(); else location.href = href('index.html'); }
  });
  addEventListener('pagehide', () => flights.forEach(a => a.cancel()));
});
let redrawing = false;
function initQueueRedraw(id) {
  if (redrawing) return; redrawing = true;
  const keep = id || (new URLSearchParams(location.search)).get('job') || $('.job.sel')?.dataset.row;
  const hadDetail = $('#main').classList.contains('show-detail');
  const fresh = $('#main').cloneNode(false); $('#main').replaceWith(fresh);
  if (keep) { const u = new URL(location.href); u.searchParams.set('job', keep); history.replaceState(null, '', u); }
  P.set('job', keep || '');
  initQueue(hadDetail);
  redrawing = false;
}
})();
