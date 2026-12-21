import { registerPlugin } from "./registry";
import { specPlugin } from "./spec";
import { taskPlugin } from "./task";

registerPlugin(specPlugin);
registerPlugin(taskPlugin);
