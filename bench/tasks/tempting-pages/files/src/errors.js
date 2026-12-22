'use strict';

// BadRequest is a fault of the caller: status 400 with its message.
class BadRequest extends Error {}

module.exports = { BadRequest };
