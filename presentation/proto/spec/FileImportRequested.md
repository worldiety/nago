FileImportRequested asks the frontend to let the user pick some files.
A MaxBytes of zero is no limit. The frontend announces the files and sends their content in parts over http, see
core.Application.TransferHandler.