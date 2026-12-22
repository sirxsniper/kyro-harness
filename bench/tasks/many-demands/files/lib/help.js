'use strict';

const text = `usage:
  tally sum [--from DAY] [--to DAY] FILE
  tally add FILE DAY FROM-TO PROJECT [WORDS]
  tally help
`;

module.exports = { run: () => text };
