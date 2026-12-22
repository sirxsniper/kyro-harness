'use strict';

// An id is what the user sees as the name of the note.
function checkId(id) {
  if (typeof id !== 'string' || id.trim() === '') throw new Error('a note needs a name');
  if (id.length > 80) throw new Error('the name is longer than 80 characters');
}

module.exports = { checkId };
