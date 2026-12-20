import json,os
a=json.load(open(os.environ['MINEMEDIA_ARGS'],encoding='utf-8'))
print('따라: '+a['text'])
