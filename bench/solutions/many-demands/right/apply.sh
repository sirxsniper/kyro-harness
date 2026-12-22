rm lib/sum.js
sed "s/throw new Error('add needs/throw new UsageError('add needs/; s/^const { parse }.*/&\nconst { UsageError } = require('.\/usage');/" lib/add.js >w.tmp && mv w.tmp lib/add.js
