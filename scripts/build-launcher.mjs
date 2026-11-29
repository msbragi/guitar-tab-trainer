import { createHash } from 'node:crypto';
import {
  cpSync,
  existsSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  rmSync,
  statSync,
  writeFileSync,
} from 'node:fs';
import { execFileSync } from 'node:child_process';
import { join, resolve } from 'node:path';

const rootDir = resolve(import.meta.dirname, '..');
const webDistDir = join(rootDir, 'apps', 'web', 'dist', 'web', 'browser');
const launcherDir = join(rootDir, 'launcher');
const launcherWebDir = join(launcherDir, 'web');
const releaseDir = join(rootDir, 'dist', 'release');

const GO_TARGETS = {
  windows: [{ goos: 'windows', goarch: 'amd64', output: 'guitar-tab-trainer-windows-amd64.exe' }],
  linux: [{ goos: 'linux', goarch: 'amd64', output: 'guitar-tab-trainer-linux-amd64' }],
  macos: [
    { goos: 'darwin', goarch: 'arm64', output: 'guitar-tab-trainer-macos-arm64' },
    { goos: 'darwin', goarch: 'amd64', output: 'guitar-tab-trainer-macos-amd64' },
  ],
};

const VALID_TARGETS = new Set(['all', 'web', 'windows', 'linux', 'macos']);

function printHelp() {
  console.log(`Usage: node scripts/build-launcher.mjs [options]

Options:
  --version <ver>     Version injected into the UI and Go binaries (default: GTT_VERSION or 0.1.0-dev)
  --target <list>     Comma-separated targets: all, web, windows, linux, macos (default: all)
  --base-href <path>  Optional Angular --base-href (default: /)
  --skip-web-build    Reuse existing apps/web/dist/web/browser without rebuilding Angular
  --help              Show this help message
`);
}

function parseCliArgs() {
  const args = process.argv.slice(2);
  let version = process.env.GTT_VERSION ? process.env.GTT_VERSION.replace(/^v/, '') : '0.1.0-dev';
  let targetRaw = 'all';
  let baseHref = '';
  let skipWebBuild = false;

  for (let i = 0; i < args.length; i++) {
    const arg = args[i];
    if (arg === '--help' || arg === '-h') {
      printHelp();
      process.exit(0);
    } else if (arg === '--version' && args[i + 1]) {
      version = args[++i].replace(/^v/, '');
    } else if (arg.startsWith('--version=')) {
      version = arg.slice('--version='.length).replace(/^v/, '');
    } else if (arg === '--target' && args[i + 1]) {
      targetRaw = args[++i];
    } else if (arg.startsWith('--target=')) {
      targetRaw = arg.slice('--target='.length);
    } else if (arg === '--base-href' && args[i + 1]) {
      baseHref = args[++i];
    } else if (arg.startsWith('--base-href=')) {
      baseHref = arg.slice('--base-href='.length);
    } else if (arg === '--skip-web-build') {
      skipWebBuild = true;
    } else {
      console.error(`Unknown argument: ${arg}`);
      printHelp();
      process.exit(1);
    }
  }

  const requested = targetRaw
    .split(',')
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean);

  if (requested.length === 0) {
    console.error('At least one target must be specified.');
    process.exit(1);
  }

  for (const t of requested) {
    if (!VALID_TARGETS.has(t)) {
      console.error(`Invalid target "${t}". Valid targets: ${[...VALID_TARGETS].join(', ')}`);
      process.exit(1);
    }
  }

  const targets = requested.includes('all')
    ? new Set(['web', 'windows', 'linux', 'macos'])
    : new Set(requested);

  return { version, targets, baseHref, skipWebBuild };
}

function run(cmd, args, options = {}) {
  console.log(`> ${cmd} ${args.join(' ')}`);
  execFileSync(cmd, args, {
    cwd: rootDir,
    stdio: ['ignore', 'inherit', 'inherit'],
    env: {
      ...process.env,
      CI: 'true',
      NG_CLI_ANALYTICS: 'false',
    },
    ...options,
  });
}

function cleanLauncherWeb() {
  mkdirSync(launcherWebDir, { recursive: true });
  for (const entry of readdirSync(launcherWebDir)) {
    if (entry === '.gitkeep') continue;
    rmSync(join(launcherWebDir, entry), { recursive: true, force: true });
  }
}

function createWebZip(sourceDir, outZip) {
  const pyScript = [
    'import os, sys, zipfile',
    'src, out = sys.argv[1], sys.argv[2]',
    'with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as zf:',
    '    for base, dirs, files in os.walk(src):',
    '        dirs.sort()',
    '        for name in sorted(files):',
    '            full = os.path.join(base, name)',
    '            rel = os.path.relpath(full, src)',
    '            zf.write(full, rel)',
  ].join('\n');
  run('python3', ['-c', pyScript, sourceDir, outZip]);
}

function writeChecksums(dir) {
  const entries = readdirSync(dir)
    .filter((name) => name !== 'SHA256SUMS.txt' && statSync(join(dir, name)).isFile())
    .sort();
  const lines = entries.map((name) => {
    const hash = createHash('sha256').update(readFileSync(join(dir, name))).digest('hex');
    return `${hash}  ${name}`;
  });
  writeFileSync(join(dir, 'SHA256SUMS.txt'), `${lines.join('\n')}\n`, 'utf8');
}

const { version, targets, baseHref, skipWebBuild } = parseCliArgs();
console.log(
  `Building Guitar Tab Trainer v${version} (targets: ${[...targets].join(', ')})`,
);

// 1. Build shared packages and Angular production bundle (unless --skip-web-build).
if (skipWebBuild) {
  if (!existsSync(join(webDistDir, 'index.html'))) {
    console.error(`Missing web build at ${webDistDir}. Run without --skip-web-build first.`);
    process.exit(1);
  }
  console.log(`Reusing existing web build in ${webDistDir}`);
} else {
  run('pnpm', ['build:packages']);
  const ngArgs = [
    '--filter',
    '@guitar-practice/web',
    'exec',
    'ng',
    'build',
    '--define',
    `__GTT_VERSION__=${JSON.stringify(version)}`,
  ];
  if (baseHref) {
    ngArgs.push('--base-href', baseHref);
  }
  run('pnpm', ngArgs);
}

// 2. Prepare release output directory.
rmSync(releaseDir, { recursive: true, force: true });
mkdirSync(releaseDir, { recursive: true });

// 3. Create standalone static web bundle (.zip) if requested.
if (targets.has('web')) {
  createWebZip(webDistDir, join(releaseDir, 'guitar-tab-trainer-web.zip'));
}

// 4. Embed web bundle into launcher/web and cross-compile requested Go binaries.
const selectedGoTargets = ['windows', 'linux', 'macos']
  .filter((name) => targets.has(name))
  .flatMap((name) => GO_TARGETS[name]);

if (selectedGoTargets.length > 0) {
  cleanLauncherWeb();
  try {
    cpSync(webDistDir, launcherWebDir, { recursive: true });
    const ldflags = `-s -w -X main.version=${version}`;
    for (const target of selectedGoTargets) {
      const outPath = join(releaseDir, target.output);
      run('go', ['build', '-trimpath', '-ldflags', ldflags, '-o', outPath, '.'], {
        cwd: launcherDir,
        env: {
          ...process.env,
          CGO_ENABLED: '0',
          GOOS: target.goos,
          GOARCH: target.goarch,
        },
      });
    }
  } finally {
    cleanLauncherWeb();
  }
}

// 5. Generate SHA256SUMS.txt.
writeChecksums(releaseDir);

console.log('\nRelease artifacts generated in dist/release:');
for (const name of readdirSync(releaseDir).sort()) {
  const sizeMb = (statSync(join(releaseDir, name)).size / (1024 * 1024)).toFixed(2);
  console.log(`  - ${name} (${sizeMb} MB)`);
}
