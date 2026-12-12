// Worker entry point. Only the default handler is exported here: workerd treats
// every named export of the main module as an entrypoint.

import { handle, type Env } from "./app";

export default {
  fetch(request, env) {
    return handle(request, env);
  },
} satisfies ExportedHandler<Env>;
