// Run from the repository root with node --test docs/edition.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';

const read = path=>readFileSync(new URL(path,import.meta.url),'utf8').replaceAll('\r\n','\n');
const page=read('index.html');
const [model,ui]=[...page.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g)].map(m=>m[1]);
const {questions,sources,compose}=Function(model+'\nreturn {questions,sources,compose}')();
const all=[1,2,3,4];

test('the offline edition uses the exact repository examples and the pinned Go freshness thresholds',()=>{
  assert.equal(questions.full,read('../examples/question.txt').trim());
  for(const s of sources) assert.equal(s.raw,read('../examples/'+s.file));
  assert.deepEqual(sources.map(s=>s.freshness),['Fresh','Fresh','Fresh','Stale']);
  assert.equal(sources[2].days,90);
});

test('each sentence uses the first available quote and every citation points to its original bytes',()=>{
  const result=compose('full',all);
  assert.equal(result.conflicts,3);
  assert.equal(result.stale,1);
  const sides=result.sections.flatMap(section=>section.sides);
  assert.deepEqual(sides.map(s=>s.citations.map(c=>c.source.id)),[[1,3,4],[2],[1,2,4],[3],[1],[3]]);
  for (const side of sides) assert.equal(side.sentence,side.citations[0].text);
  const context=compose('warranty',all).context;
  for(const c of [...sides.flatMap(s=>s.citations),context]){
    const file=read('../examples/'+c.source.file);
    assert.equal(Buffer.from(file).subarray(c.start,c.end).toString(),c.text);
    assert.equal(file.split('\n')[c.line-1],c.text);
  }
  const selected=compose('battery',[2,3]);
  assert.equal(selected.sections[0].sides[0].sentence,'The battery life of the Aurora X2 is 18 hours.');
});

test('all 80 source and question combinations preserve relevant disagreements, omissions and refusals',()=>{
  for(let mask=0;mask<16;mask++){
    const ids=all.filter(id=>mask & (1<<(id-1)));
    const yes=id=>ids.includes(id);
    const maps=Number(yes(1))+Number(yes(3));
    const expected={
      price:Number(ids.length>=2&&yes(2)),
      battery:Number(ids.length>=2&&yes(3)),
      maps:Number(maps===2),
      warranty:0
    };
    expected.full=expected.price+expected.battery+expected.maps;
    for(const mode of Object.keys(questions)){
      const result=compose(mode,ids);
      const refuse=mode==='warranty'||(mode==='maps'?maps:ids.length)<2;
      assert.equal(Boolean(result.refusal),refuse);
      assert.equal(result.conflicts,expected[mode]);
      assert.equal(result.stale,Number(yes(4)));
      assert.equal(result.sections.length,refuse?0:mode==='full'?3:1);
      assert.equal(Boolean(result.context),mode==='warranty'&&yes(2));
      for(const section of result.sections){
        const cited=section.sides.flatMap(side=>side.citations.map(c=>c.source.id)).sort();
        assert.deepEqual(cited,section.key==='maps'?ids.filter(id=>id===1||id===3):ids);
      }
    }
  }
});

test('the UI rebuilds after a toggle, opens the exact source and clears stale text on refusal',()=>{
  class Element {
    children=[];
    attrs={};
    append(...nodes){this.children.push(...nodes);}
    replaceChildren(...nodes){this.children=nodes;}
    setAttribute(k,v){this.attrs[k]=v;}
    showModal(){this.open=true;}
  }
  const ids=new Map([...page.matchAll(/\bid="([\w-]+)"/g)].map(m=>[m[1],new Element()]));
  const buttons=[...page.matchAll(/data-mode="(\w+)"/g)].map(m=>({dataset:{mode:m[1]},setAttribute(){}}));
  const get=id=>ids.get(id);
  const doc={getElementById:get,createElement:()=>new Element(),querySelectorAll:()=>buttons};
  Function('document',model+'\n'+ui)(doc);
  const inputs=get('sources').children.map(s=>s.children[0]);
  assert.equal(get('copy').children.length,3);
  const click=get('copy').children[0].children[2].children[1].children[0];
  click.onclick();
  assert.ok(get('evidence').open);
  assert.equal(get('passage').children[1].textContent,'The Aurora X2 costs 1200 dollars.');
  assert.match(get('file').href,/01-vendor-spec\.md#L8$/);
  inputs[1].checked=false;
  inputs[1].onchange();
  assert.match(get('summary').textContent,/2 disagreements/);
  buttons.find(b=>b.dataset.mode==='maps').onclick();
  inputs[0].checked=false;
  inputs[0].onchange();
  assert.equal(get('copy').children[0].className,'rejected');
  assert.equal(get('help').hidden,true);
  get('reset').onclick();
  assert.ok(inputs.every(input=>input.checked));
  assert.match(get('summary').textContent,/1 disagreement$/);
});
