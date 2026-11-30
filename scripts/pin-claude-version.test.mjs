import test from 'node:test';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {mkdtemp,readFile,writeFile,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';
import {pinClaude} from './pin-claude-version.mjs';
import {buildAskRequest} from '../www/src/lib/ask-request.mjs';

test('pin verifies three tarballs before replacing any lock field',async t => {
  const dir=await mkdtemp(join(tmpdir(),'cage-pin-'));
  t.after(()=>rm(dir,{recursive:true,force:true}));
  const lock=pathToFileURL(join(dir,'tool-versions.env'));
  const original=await readFile(new URL('../internal/cage/tool-versions.env',import.meta.url),'utf8');
  await writeFile(lock,original);
  const version='0.0.1', calls=[];
  let corrupt=false, wrongOrigin=false;
  const request=async(url,options)=>{
    assert.equal(options.redirect,'error');
    assert.equal(new URL(url).origin,'https://registry.npmjs.org');
    calls.push(url);
    const name=new URL(url).pathname.split('/').slice(1,3).join('/');
    const bytes=Buffer.from(name);
    if(url.endsWith('.tgz'))return new Response(corrupt?Buffer.from('bad'):bytes);
    return Response.json({name,version,optionalDependencies:{'@anthropic-ai/claude-code-linux-x64':version,'@anthropic-ai/claude-code-linux-arm64':version},
      dist:{tarball:(wrongOrigin?'https://unapproved.invalid/':'https://registry.npmjs.org/')+name+'/-/'+name.split('/')[1]+'-'+version+'.tgz',
      integrity:'sha512-'+createHash('sha512').update(bytes).digest('base64')}});
  };
  await assert.rejects(pinClaude('latest',lock,request));assert.equal(calls.length,0);
  await pinClaude(version,lock,request);assert.equal(calls.length,6);
  const saved=await readFile(lock,'utf8');
  assert.match(saved,/CAGE_CLAUDE_VERSION=0\.0\.1/);
  assert.equal([...saved.matchAll(/^CAGE_CLAUDE_\w+_SHA512=[0-9a-f]{128}$/gm)].length,3);
  corrupt=true;await assert.rejects(pinClaude(version,lock,request),/mismatch/);
  assert.equal(await readFile(lock,'utf8'),saved);
  corrupt=false; wrongOrigin=true;
  const count=calls.length;
  await assert.rejects(pinClaude(version,lock,request),/metadata/);
  assert.equal(calls.length,count+1);
  assert.equal(await readFile(lock,'utf8'),saved);
});
test('website request contains only the current question, proof and disabled collection',()=>{
  assert.deepEqual(buildAskRequest('current','proof'),{question:'current',proof:'proof',collect:false});
  assert.equal(buildAskRequest('current','proof',true).web,true);
});
test('static website shell endpoints and analytics cannot load remote code',async()=>{
  for(const name of ['install.sh','cage-install.sh']) {
    const source=await readFile(new URL('../www/public/'+name,import.meta.url),'utf8');
    assert.match(source,/verify_local_asset/);
    assert.deepEqual(source.split('\n').filter(s=>s && !s.startsWith('#')).map(s=>s.split(' ')[0]),['printf']);
  }
  const ga=await readFile(new URL('../www/src/components/GoogleAnalytics.astro',import.meta.url),'utf8');
  assert.doesNotMatch(ga,/script|gtag|googletagmanager|PUBLIC_GA_/i);
});
