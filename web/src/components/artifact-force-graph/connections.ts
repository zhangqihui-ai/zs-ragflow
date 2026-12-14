import { type IArtifactGraphRelation } from '@/interfaces/database/dataset';

export interface GraphConnection {
  id: string;
  from: string;
  to: string;
  relations: IArtifactGraphRelation[];
  bidirectional: boolean;
}

export function groupGraphRelations(relations: IArtifactGraphRelation[]) {
  const connections = new Map<string, GraphConnection>();
  for (const relation of relations) {
    const { from, to } = relation;
    const id = JSON.stringify(from < to ? [from, to] : [to, from]);
    const connection = connections.get(id);
    if (connection) {
      connection.relations.push(relation);
      connection.bidirectional ||= from !== connection.from;
    } else {
      connections.set(id, {
        id,
        from,
        to,
        relations: [relation],
        bidirectional: false,
      });
    }
  }
  return [...connections.values()];
}
