/** @param {string} question @param {string} proof @param {boolean} [web] */
export function buildAskRequest(question, proof, web = false) {
  return { question, proof, collect: false, ...(web === true ? {web: true} : {}) };
}
