export function buildAskRequest(question: string, proof: string, web?: boolean): {
  question: string;
  proof: string;
  collect: false;
  web?: true;
};
