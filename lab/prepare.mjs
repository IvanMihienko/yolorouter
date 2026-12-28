// State is private and outside the Vite root. Never load an operator config.
import { randomBytes, createHash } from 'node:crypto'
import { mkdirSync, readFileSync, writeFileSync, existsSync, chmodSync } from 'node:fs'
import { zstdDecompressSync } from 'node:zlib'
import { fileURLToPath } from 'node:url'
import { join } from 'node:path'

const root = fileURLToPath(new URL('../.scratch/lab/', import.meta.url))
process.umask(0o077)
mkdirSync(root, { recursive: true })
chmodSync(root, 0o700)
const pkg = fileURLToPath(new URL('./node_modules/lmfpd-data/', import.meta.url))
const bundle = readFileSync(join(pkg, 'bundle.json'))
const file = JSON.parse(bundle).files['shared_detector.bin']
const data = zstdDecompressSync(Buffer.concat(file.parts.map(p => readFileSync(join(pkg, 'chunks', p)))))
if (createHash('sha256').update(data).digest('hex') !== file.sha256) throw Error('Invalid fingerprint fixture')
const header = Buffer.alloc(4)
header.writeUInt32LE(bundle.length)
const bank = join(root, 'data.bin')
const fixture = Buffer.concat([header, bundle, data])
if (!existsSync(bank)) writeFileSync(bank, fixture, { flag: 'wx' })
else if (!readFileSync(bank).equals(fixture)) throw Error('Stale lab data.bin; stop lab and regenerate this fixture')
for (const env of ['dev', 'stage']) {
  const dir = join(root, env)
  const config = join(dir, 'configs/config.yaml')
  const login = join(dir, 'admin.json')
  mkdirSync(join(dir, 'configs'), { recursive: true })
  mkdirSync(join(dir, 'data'), { recursive: true })
  if (!existsSync(config)) {
    if (existsSync(login) || existsSync(join(dir, 'data/yolorouter.db'))) throw Error('Missing existing config')
    writeFileSync(config, `server:
  port: ${env === 'dev' ? 8081 : 8080}
  loopback_only: ${env === 'dev'}
database:
  driver: sqlite
  sqlite_path: ../data/yolorouter.db
security:
  provider_master_key: "${randomBytes(32).toString('base64')}"
  allow_private_upstreams: true
update:
  enabled: false
price_catalog:
  endpoint: ""
`, { flag: 'wx' })
    writeFileSync(login, JSON.stringify({ username: `lab-${env}`, password: 'Lab7' + randomBytes(22).toString('hex') }), { flag: 'wx' })
  }
  if (!existsSync(login)) throw Error('Missing lab admin file')
}
