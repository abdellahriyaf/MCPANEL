// Test player: joins a throwaway server on this machine and prints what it
// holds in the first two hotbar slots. Used only by item-tests.sh.
const mineflayer = require('mineflayer')
const [version, port] = process.argv.slice(2)
const bot = mineflayer.createBot({ host: '127.0.0.1', port: Number(port), username: 'PanelBot', auth: 'offline', version })
const slot = (n) => { const i = bot.inventory.slots[n]; return i ? `${i.name}:${i.count}` : 'empty' }
bot.once('spawn', () => setInterval(() => console.log(`HOLDS ${slot(36)} ${slot(37)}`), 1000))
bot.on('kicked', (r) => { console.log('KICKED', JSON.stringify(r)); process.exit(1) })
bot.on('error', (e) => { console.log('ERROR', e.message); process.exit(1) })
bot.on('end', () => process.exit(0))
process.on('SIGTERM', () => bot.quit())
