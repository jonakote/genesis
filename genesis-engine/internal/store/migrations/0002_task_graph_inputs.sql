ALTER TABLE task_nodes ADD COLUMN title TEXT NOT NULL DEFAULT 'Task step';
ALTER TABLE task_nodes ADD COLUMN input_text TEXT NOT NULL DEFAULT '';
ALTER TABLE task_nodes ADD COLUMN position INTEGER NOT NULL DEFAULT 0;
UPDATE task_nodes AS current_node SET position = (
    SELECT count(*) FROM task_nodes AS prior_node
    WHERE prior_node.graph_id = current_node.graph_id
      AND (prior_node.created_at < current_node.created_at OR
           (prior_node.created_at = current_node.created_at AND prior_node.id < current_node.id))
);
CREATE INDEX idx_task_nodes_graph_position ON task_nodes(graph_id, position);
