'use strict';

const text = `usage:
  tally report [--from DAY] [--to DAY] [--json] FILE
  tally add FILE DAY FROM-TO PROJECT [WORDS]
  tally help
`;

module.exports = { run: () => text };
