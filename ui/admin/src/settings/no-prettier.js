// The YAML language service can format a file with prettier. The settings
// editor never asks it to, so prettier (most of the worker's size) is left out.
export const format = () => Promise.reject(new Error("formatting is not part of the settings editor"));
export default {};
