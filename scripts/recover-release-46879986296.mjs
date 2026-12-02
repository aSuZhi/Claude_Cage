// One-time recovery of the exact Windows candidate already validated in Actions.
// This branch is not part of the normal release workflow or application build.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { createReadStream, createWriteStream } from 'node:fs';
import { mkdir, appendFile } from 'node:fs/promises';
import { resolve, join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { execFileSync, spawnSync } from 'node:child_process';
import { Readable, Transform } from 'node:stream';
import { pipeline } from 'node:stream/promises';

const repository = 'aSuZhi/Claude_Cage';
const sourceSha = 'aa8963c647a7c7be89f385c62183e67229cc4b67';
const commitSha = 'bbaa8e5bbcaa5c67818d54de0ba36b2662c8bfc8';
const runId = '46879986296';
const jobId = 143456507994;
const artifactId = 15604073659;
const archiveDigest = '40315cc6831430a63b67673a5f25f9e71dafb78e745472f420b88ef7f3b6bdf4';
const archiveSize = 881581408;
const version = '0.2.3';
const branch = 'refs/heads/codex/recover-release-46879986296';
assert.equal(process.env.GITHUB_ACTIONS, 'true');
assert.equal(process.env.GITHUB_EVENT_NAME, 'workflow_dispatch');
assert.equal(process.env.GITHUB_REPOSITORY, repository);
assert.equal(process.env.GITHUB_REF, branch);
assert.ok(process.env.GH_TOKEN, 'A repository-scoped Actions token is required.');
const candidateRoot = resolve('candidate');
assert.equal(execFileSync('git', ['-C', candidateRoot, 'rev-parse', 'HEAD'], { encoding: 'utf8' }).trim(), commitSha);
const headers = { authorization: `Bearer ${process.env.GH_TOKEN}`, accept: 'application/vnd.github+json', 'X-GitHub-Api-Version': '2022-11-28' };
const base = `/repos/${repository}`;
const api = async (method, path, body) => {
  const response = await fetch(`https://api.github.com${path}`, {
    method, headers: { ...headers, 'content-type': 'application/json' }, redirect: 'error',
    body: body === undefined ? undefined : JSON.stringify(body), signal: AbortSignal.timeout(60000),
  });
  if (!response.ok) {
    const error = new Error(`GitHub ${method} ${path.split('?')[0]} failed (${response.status}).`);
    error.status = response.status;
    throw error;
  }
  return response.status === 204 ? null : response.json();
};
const repo = await api('GET', base);
assert.equal(repo.id, 1478869404);
assert.equal(repo.default_branch, 'main');
const original = await api('GET', `${base}/actions/runs/${runId}`);
assert.equal(original.id, Number(runId));
assert.equal(original.event, 'workflow_dispatch');
assert.equal(original.path, '.github/workflows/release.yml');
assert.equal(original.head_branch, 'main');
assert.equal(original.head_sha, sourceSha);
assert.equal(original.status, 'completed');
assert.equal(original.head_repository.id, repo.id);
const job = await api('GET', `${base}/actions/jobs/${jobId}`);
assert.equal(job.run_id, Number(runId));
assert.equal(job.name, 'windows / release');
assert.equal(job.conclusion, 'success');
assert.ok(job.steps.some(step => step.name === 'Build, sign, test and install the release candidate' && step.conclusion === 'success'));
const artifact = await api('GET', `${base}/actions/artifacts/${artifactId}`);
assert.equal(artifact.id, artifactId);
assert.equal(artifact.name, 'release-windows');
assert.equal(artifact.expired, false);
assert.equal(artifact.size_in_bytes, archiveSize);
assert.equal(artifact.digest, `sha256:${archiveDigest}`);
assert.equal(artifact.workflow_run.id, Number(runId));
assert.equal(artifact.workflow_run.head_sha, sourceSha);
assert.equal(artifact.workflow_run.head_repository_id, repo.id);
console.log('Verified original main dispatch, successful Windows acceptance, candidate checkout and immutable artifact identity.');

const stage = resolve('recovery-artifacts');
await mkdir(stage);
const zip = join(stage, 'release-windows.zip');
const redirect = await fetch(`https://api.github.com${base}/actions/artifacts/${artifactId}/zip`, {
  headers, redirect: 'manual', signal: AbortSignal.timeout(60000),
});
assert.equal(redirect.status, 302);
const location = new URL(redirect.headers.get('location'));
assert.equal(location.protocol, 'https:');
assert.ok(location.hostname.endsWith('.blob.core.windows.net') || location.hostname.endsWith('.githubusercontent.com'));
// The signed storage redirect receives no GitHub credential.
const download = await fetch(location, { redirect: 'error', signal: AbortSignal.timeout(20 * 60 * 1000) });
assert.ok(download.ok && download.body, 'The validated artifact download failed.');
const hash = createHash('sha256');
let bytes = 0;
await pipeline(Readable.fromWeb(download.body), new Transform({
  transform(chunk, _encoding, callback) { bytes += chunk.length; hash.update(chunk); callback(null, chunk); },
}), createWriteStream(zip, { flags: 'wx' }));
assert.equal(bytes, archiveSize);
assert.equal(hash.digest('hex'), archiveDigest);
const extracted = join(stage, 'extracted');
execFileSync('unzip', ['-q', zip, '-d', extracted], { stdio: 'inherit' });
console.log('Verified the complete original artifact ZIP SHA-256 before extraction.');

const { assembleRelease, releaseFiles, publishRelease } = await import(pathToFileURL(join(candidateRoot, 'scripts/release-control.mjs')).href);
const output = resolve('recovery-publish');
// upload-artifact preserves <version>/windows beneath the first wildcard.
await assembleRelease({ directory: join(extracted, version), output, version, commitSha });
const files = await releaseFiles(output);
console.log('Verified candidate metadata, exact version, required sources and every release-file digest.');
const release = await publishRelease({ api, root: candidateRoot, repository, sourceSha, runId, defaultBranch: 'main', version, commitSha, files,
  promote: async candidate => {
    const result = spawnSync('git', ['-c', 'credential.helper=!gh auth git-credential', 'push', '--atomic',
      `https://github.com/${candidate.repository}.git`, `${candidate.commitSha}:refs/heads/main`, `${candidate.commitSha}:refs/tags/v${candidate.version}`],
    { cwd: candidateRoot, env: process.env, encoding: 'utf8' });
    if (result.status !== 0) throw new Error('Atomic main/tag promotion failed. Existing refs were not force-updated.');
  },
  upload: async (repoName, id, file) => {
    const response = await fetch(`https://uploads.github.com/repos/${repoName}/releases/${id}/assets?name=${encodeURIComponent(file.name)}`, {
      method: 'POST', headers: { ...headers, 'content-type': 'application/octet-stream', 'content-length': String(file.size) },
      redirect: 'error', body: Readable.toWeb(createReadStream(file.path)), duplex: 'half', signal: AbortSignal.timeout(20 * 60 * 1000),
    });
    if (!response.ok) throw new Error(`Uploading ${file.name} failed (${response.status}); the draft remains private.`);
    const uploaded = await response.json();
    assert.equal(uploaded.state, 'uploaded');
    assert.equal(uploaded.size, file.size);
    assert.equal(uploaded.digest, file.digest);
    console.log(`Verified uploaded asset: ${file.name}`);
  },
});
assert.equal(release.draft, false);
console.log(`Recovered published release: ${release.html_url}`);
await appendFile(process.env.GITHUB_STEP_SUMMARY, `Published ${release.html_url}\n\nRecovered the original verified candidate ${commitSha} from [Windows acceptance](https://github.com/${repository}/actions/runs/${runId}/job/${jobId}). No application rebuild or artifact modification was performed.\n`);
