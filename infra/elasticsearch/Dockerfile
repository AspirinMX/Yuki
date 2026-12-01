ARG ES_VERSION=8.17.4
FROM docker.elastic.co/elasticsearch/elasticsearch:${ES_VERSION}

ARG ES_VERSION=8.17.4
# Install infinilabs analysis-ik for Chinese ik_max_word (index) + ik_smart (search) tokenization.
RUN elasticsearch-plugin install --batch "https://get.infini.cloud/elasticsearch/analysis-ik/${ES_VERSION}"
