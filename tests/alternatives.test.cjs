const {test} = require('node:test')
const assert = require('node:assert/strict')
const vm = require('node:vm')
const html = require('node:fs').readFileSync(__dirname + '/../docs/index.html','utf8')
const script = html.split('<script id="model">')[1].split('</script>')[0]
const {alternatives,compose} = vm.runInNewContext(script+';({alternatives,compose})',{TextEncoder})
for (const mode of ['full','price','battery','maps','warranty']) {
  test(mode+' previews match every single-source toggle',()=>{
    for(let mask=0;mask<16;mask++){
      const ids = [1,2,3,4].filter(id=>mask & (1<<(id-1)))
      const original = ids.slice()
      const rows = alternatives(mode,ids)
      assert.equal(rows.length,4)
      rows.forEach((row,i)=>{
        const next = [1,2,3,4].filter(id=>(mask ^ (1<<i)) & (1<<(id-1)))
        const expected = compose(mode,next)
        assert.equal(row.source.id,i+1)
        assert.equal(row.remove,ids.includes(i+1))
        assert.equal(row.relevant,expected.relevant)
        assert.equal(row.outcome==='Brief withheld',Boolean(expected.refusal))
        if (!expected.refusal) assert.equal(row.outcome.startsWith('Disputed'),expected.conflicts>0)
      })
      assert.deepEqual(ids,original)
    }
  })
}
test('removing retailer resolves price but leaves two other disputes',()=>{
  assert.equal(alternatives('full',[1,2,3,4])[1].outcome,'Disputed · Battery life, Offline maps')
})
