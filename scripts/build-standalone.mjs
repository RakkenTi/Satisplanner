import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import zlib from 'node:zlib';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const ROOT_DIR = path.resolve(__dirname, '..');
const DIST_DIR = path.join(ROOT_DIR, 'dist');
const STANDALONE_DIR = path.join(ROOT_DIR, 'standalone');
const STANDALONE_DIST_DIR = path.join(STANDALONE_DIR, 'dist');
const RELEASE_DIR = path.join(ROOT_DIR, 'release');

const ALL_TARGETS = [
  { goos: 'linux', goarch: 'amd64', ext: '', archive: 'tar.gz' },
  { goos: 'linux', goarch: 'arm64', ext: '', archive: 'tar.gz' },
  { goos: 'windows', goarch: 'amd64', ext: '.exe', archive: 'zip' },
  { goos: 'windows', goarch: 'arm64', ext: '.exe', archive: 'zip' },
  { goos: 'darwin', goarch: 'amd64', ext: '', archive: 'tar.gz' },
  { goos: 'darwin', goarch: 'arm64', ext: '', archive: 'tar.gz' },
];

const CRC_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let k = 0; k < 8; k++) {
      c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[i] = c >>> 0;
  }
  return table;
})();

function crc32(buf) {
  let crc = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    crc = CRC_TABLE[(crc ^ buf[i]) & 0xff] ^ (crc >>> 8);
  }
  return (crc ^ 0xffffffff) >>> 0;
}

function writeTarGz(archivePath, entryName, fileData, mode = 0o755) {
  const header = Buffer.alloc(512, 0);
  const writeOctal = (offset, length, value) => {
    const str = value.toString(8).padStart(length - 1, '0');
    header.write(str, offset, length - 1, 'ascii');
    header[offset + length - 1] = 0;
  };

  header.write(entryName, 0, Math.min(entryName.length, 100), 'utf8');
  writeOctal(100, 8, mode);
  writeOctal(108, 8, 0);
  writeOctal(116, 8, 0);
  writeOctal(124, 12, fileData.length);
  writeOctal(136, 12, Math.floor(Date.now() / 1000));
  header.fill(0x20, 148, 156);
  header[156] = 0x30; // '0' regular file
  header.write('ustar\0', 257, 6, 'ascii');
  header.write('00', 263, 2, 'ascii');

  let sum = 0;
  for (let i = 0; i < 512; i++) sum += header[i];
  header.write(sum.toString(8).padStart(6, '0'), 148, 6, 'ascii');
  header[154] = 0;
  header[155] = 0x20;

  const padLen = (512 - (fileData.length % 512)) % 512;
  const tarBuf = Buffer.concat([header, fileData, Buffer.alloc(padLen, 0), Buffer.alloc(1024, 0)]);
  fs.writeFileSync(archivePath, zlib.gzipSync(tarBuf, { level: 9 }));
}

function writeZip(archivePath, entryName, fileData, mode = 0o100755) {
  const nameBuf = Buffer.from(entryName, 'utf8');
  const compressed = zlib.deflateRawSync(fileData, { level: 9 });
  const crc = crc32(fileData);

  const localHeader = Buffer.alloc(30 + nameBuf.length);
  localHeader.writeUInt32LE(0x04034b50, 0);
  localHeader.writeUInt16LE(20, 4); // version needed
  localHeader.writeUInt16LE(0, 6); // flags
  localHeader.writeUInt16LE(8, 8); // deflate
  localHeader.writeUInt16LE(0, 10); // mod time
  localHeader.writeUInt16LE(0x5421, 12); // mod date
  localHeader.writeUInt32LE(crc, 14);
  localHeader.writeUInt32LE(compressed.length, 18);
  localHeader.writeUInt32LE(fileData.length, 22);
  localHeader.writeUInt16LE(nameBuf.length, 26);
  localHeader.writeUInt16LE(0, 28);
  nameBuf.copy(localHeader, 30);

  const centralHeader = Buffer.alloc(46 + nameBuf.length);
  centralHeader.writeUInt32LE(0x02014b50, 0);
  centralHeader.writeUInt16LE((3 << 8) | 20, 4); // Unix + 2.0
  centralHeader.writeUInt16LE(20, 6);
  centralHeader.writeUInt16LE(0, 8);
  centralHeader.writeUInt16LE(8, 10);
  centralHeader.writeUInt16LE(0, 12);
  centralHeader.writeUInt16LE(0x5421, 14);
  centralHeader.writeUInt32LE(crc, 16);
  centralHeader.writeUInt32LE(compressed.length, 20);
  centralHeader.writeUInt32LE(fileData.length, 24);
  centralHeader.writeUInt16LE(nameBuf.length, 28);
  centralHeader.writeUInt16LE(0, 30);
  centralHeader.writeUInt16LE(0, 32);
  centralHeader.writeUInt16LE(0, 34);
  centralHeader.writeUInt16LE(0, 36);
  centralHeader.writeUInt32LE((mode << 16) >>> 0, 38);
  centralHeader.writeUInt32LE(0, 42); // local header offset
  nameBuf.copy(centralHeader, 46);

  const centralOffset = localHeader.length + compressed.length;
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(0, 4);
  eocd.writeUInt16LE(0, 6);
  eocd.writeUInt16LE(1, 8);
  eocd.writeUInt16LE(1, 10);
  eocd.writeUInt32LE(centralHeader.length, 12);
  eocd.writeUInt32LE(centralOffset, 16);
  eocd.writeUInt16LE(0, 20);

  fs.writeFileSync(archivePath, Buffer.concat([localHeader, compressed, centralHeader, eocd]));
}

function copyDirRecursive(src, dst) {
  fs.mkdirSync(dst, { recursive: true });
  for (const entry of fs.readdirSync(src, { withFileTypes: true })) {
    if (entry.name === 'CNAME') continue;
    const srcPath = path.join(src, entry.name);
    const dstPath = path.join(dst, entry.name);
    if (entry.isDirectory()) {
      copyDirRecursive(srcPath, dstPath);
    } else {
      fs.copyFileSync(srcPath, dstPath);
    }
  }
}

function syncEmbeddedDist() {
  fs.mkdirSync(STANDALONE_DIST_DIR, { recursive: true });
  for (const entry of fs.readdirSync(STANDALONE_DIST_DIR)) {
    if (entry === '.gitkeep') continue;
    fs.rmSync(path.join(STANDALONE_DIST_DIR, entry), { recursive: true, force: true });
  }
  copyDirRecursive(DIST_DIR, STANDALONE_DIST_DIR);
}

function goEnvOutput(name) {
  return execFileSync('go', ['env', name], {
    cwd: STANDALONE_DIR,
    encoding: 'utf8',
  }).trim();
}

function sha256File(filePath) {
  const data = fs.readFileSync(filePath);
  return createHash('sha256').update(data).digest('hex');
}

function formatMB(bytes) {
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function main() {
  const args = new Set(process.argv.slice(2));
  const buildAll = args.has('--all');
  const skipWeb = args.has('--skip-web');

  const pkg = JSON.parse(fs.readFileSync(path.join(ROOT_DIR, 'package.json'), 'utf8'));
  const version = pkg.version || '0.1.0';

  if (!skipWeb) {
    console.log('Building web frontend...');
    const npmCmd = process.platform === 'win32' ? 'npm.cmd' : 'npm';
    execFileSync(npmCmd, ['run', 'build'], { cwd: ROOT_DIR, stdio: 'inherit' });
  }

  if (!fs.existsSync(path.join(DIST_DIR, 'index.html'))) {
    throw new Error('dist/index.html missing; run npm run build first');
  }

  syncEmbeddedDist();
  fs.mkdirSync(RELEASE_DIR, { recursive: true });

  const hostGoos = goEnvOutput('GOOS');
  const hostGoarch = goEnvOutput('GOARCH');

  const targets = buildAll
    ? ALL_TARGETS
    : [
        {
          goos: hostGoos,
          goarch: hostGoarch,
          ext: hostGoos === 'windows' ? '.exe' : '',
          archive: null,
        },
      ];

  const checksums = [];

  for (const t of targets) {
    const binName = buildAll
      ? `satisplanner-${t.goos}-${t.goarch}${t.ext}`
      : `satisplanner${t.ext}`;
    const outPath = path.join(RELEASE_DIR, binName);
    const ldflags = `-s -w -X main.version=${version}`;

    console.log(`Compiling ${binName} (${t.goos}/${t.goarch})...`);
    execFileSync('go', ['build', '-trimpath', '-ldflags', ldflags, '-o', outPath, '.'], {
      cwd: STANDALONE_DIR,
      stdio: 'inherit',
      env: {
        ...process.env,
        CGO_ENABLED: '0',
        GOOS: t.goos,
        GOARCH: t.goarch,
      },
    });

    const binSize = fs.statSync(outPath).size;
    console.log(`  Built ${binName} (${formatMB(binSize)})`);
    checksums.push(`${sha256File(outPath)}  ${binName}`);

    if (t.archive) {
      const data = fs.readFileSync(outPath);
      const entryName = `satisplanner${t.ext}`;
      const archiveName = `satisplanner-${version}-${t.goos}-${t.goarch}.${t.archive}`;
      const archivePath = path.join(RELEASE_DIR, archiveName);
      if (t.archive === 'tar.gz') {
        writeTarGz(archivePath, entryName, data);
      } else {
        writeZip(archivePath, entryName, data);
      }
      const arcSize = fs.statSync(archivePath).size;
      console.log(`  Packaged ${archiveName} (${formatMB(arcSize)})`);
      checksums.push(`${sha256File(archivePath)}  ${archiveName}`);
    }
  }

  if (buildAll) {
    const sumsPath = path.join(RELEASE_DIR, 'SHA256SUMS.txt');
    fs.writeFileSync(sumsPath, `${checksums.join('\n')}\n`);
    console.log(`Wrote ${path.relative(ROOT_DIR, sumsPath)}`);
  }
}

main();
